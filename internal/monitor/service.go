// Package monitor runs the checks: every Interval it probes all nodes and
// rotates the addresses of those that are blocked.
package monitor

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/Septrum101/lightsailMon/internal/config"
	"github.com/Septrum101/lightsailMon/internal/httpclient"
	"github.com/Septrum101/lightsailMon/internal/ipfamily"
	"github.com/Septrum101/lightsailMon/internal/node"
)

const (
	shutdownTimeout = 15 * time.Second

	// The connectivity gate is retried with short waits so a momentary blip
	// doesn't skip the whole cycle.
	gateRetries    = 2
	gateMinBackoff = time.Second
	gateMaxBackoff = 3 * time.Second
)

// Service is one run of the tool: the nodes, the schedule and the worker
// pool. A config reload builds a new one in its place.
type Service struct {
	cfg    *config.Config
	logger *slog.Logger
	nodes  []*node.Node
	// client is behind every node: the one that allocates and releases the
	// managed static IP when the node's IPv4 is rotated.
	client map[*node.Node]staticIPClient
	wg     sync.WaitGroup
	// sched counts the goroutine that runs the checks on the interval. It is
	// kept apart from wg: renew waits for wg, from that very goroutine.
	sched sync.WaitGroup
	// http reaches the internet over one address family each, for the
	// connectivity checks.
	http   map[ipfamily.Family]*httpclient.Client
	worker chan struct{}
	ctx    context.Context
	cancel context.CancelFunc
	mu     sync.Mutex
	closed bool
}

// New builds the service from the config and reads every instance once. An
// instance that cannot be read now is only logged: every cycle reads it
// again, so it recovers without a restart.
func New(cfg *config.Config) (*Service, error) {
	logger, err := newLogger(cfg)
	if err != nil {
		return nil, err
	}
	// One logger for the whole run, also for the parts that log through
	// slog's default: the config file watch and the DDNS clients.
	slog.SetDefault(logger)

	s := &Service{
		cfg:    cfg,
		logger: logger,
		http:   map[ipfamily.Family]*httpclient.Client{},
		worker: make(chan struct{}, cfg.Concurrent),
		client: map[*node.Node]staticIPClient{},
	}
	s.ctx, s.cancel = context.WithCancel(context.Background())

	// Each family gets a client that dials over that family only.
	for _, f := range []ipfamily.Family{ipfamily.IPv4, ipfamily.IPv6} {
		s.http[f] = httpclient.New(httpclient.Options{
			Timeout:       time.Duration(cfg.Timeout) * time.Second,
			Retries:       gateRetries,
			MinBackoff:    gateMinBackoff,
			MaxBackoff:    gateMaxBackoff,
			RetryOnStatus: httpclient.AnyError,
			Network:       string(f),
		})
	}

	ddns, notifier := "off", "off"
	if cfg.DDNS.Enabled() {
		ddns = cfg.DDNS.Provider
	}
	if cfg.Notify.Enabled() {
		notifier = cfg.Notify.Provider
	}
	logger.Info("settings",
		"log_level", cfg.LogLevel,
		"concurrent", cfg.Concurrent,
		"ddns", ddns,
		"notifier", notifier,
		"ipv6", cfg.IPv6,
	)

	nodes, err := s.buildNodes()
	if err != nil {
		s.cancel()
		return nil, err
	}
	s.nodes = nodes
	return s, nil
}

// newLogger returns the logger of the run: one line per record on stderr,
// with the source file from debug level down.
func newLogger(cfg *config.Config) (*slog.Logger, error) {
	level, err := config.ParseLogLevel(cfg.LogLevel)
	if err != nil {
		return nil, fmt.Errorf("log level: %w", err)
	}
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level:     level,
		AddSource: level <= slog.LevelDebug,
	})), nil
}

// Start runs the first check right away, then one every Interval.
func (s *Service) Start() {
	s.Check()

	s.sched.Add(1)
	go func() {
		defer s.sched.Done()
		runEvery(s.ctx, time.Duration(s.cfg.Interval)*time.Second, s.Check)
	}()

	s.logger.Info("started", "nodes", len(s.nodes), "interval", time.Duration(s.cfg.Interval)*time.Second)
}

// runEvery calls fn at every tick of the interval, until ctx is done.
func runEvery(ctx context.Context, interval time.Duration, fn func()) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	runOnTicks(ctx, ticker.C, fn)
}

// runOnTicks calls fn at every tick it is given, until ctx is done. The
// calls run one at a time, so a tick that comes up while fn still runs is
// dropped rather than made up for: the schedule stays on its grid.
func runOnTicks(ctx context.Context, ticks <-chan time.Time, fn func()) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
			if ctx.Err() != nil {
				return
			}
			fn()
			// The tick that came up during fn, if any, is not owed a run.
			select {
			case <-ticks:
			default:
			}
		}
	}
}

func (s *Service) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.mu.Unlock()
	s.logger.Info("stopping")

	s.cancel()

	// wait for in-flight work to finish, bounded
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		s.sched.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(shutdownTimeout):
		s.logger.Warn("gave up waiting for in-flight tasks", "timeout", shutdownTimeout)
	}
}

// acquire takes a worker-pool slot; returns false once the service is closing.
func (s *Service) acquire() bool {
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return false
	}

	select {
	case s.worker <- struct{}{}:
		return true
	case <-s.ctx.Done():
		return false
	}
}

// Check is one check: the connectivity gate, then every node, then the
// rotations.
func (s *Service) Check() {
	// Without a way out of its own, the host can say nothing about the nodes.
	if !s.hostOnline(ipfamily.IPv4) {
		return
	}

	hasIPv6 := false
	if s.cfg.IPv6 {
		hasIPv6 = s.hostOnline(ipfamily.IPv6)
	}
	if s.watchesIPv6() && !hasIPv6 {
		// Said once per cycle, not once per node: it goes for all of them.
		reason := "this host has no IPv6 connectivity"
		if !s.cfg.IPv6 {
			reason = "Ipv6 is off in the config"
		}
		s.logger.Warn("tcp6 checks skipped", "reason", reason)
	}

	s.renew(s.blockedNodes(hasIPv6))
}

// watchesIPv6 reports whether any node is checked over tcp6.
func (s *Service) watchesIPv6() bool {
	return slices.ContainsFunc(s.nodes, func(n *node.Node) bool {
		return n.Family == ipfamily.IPv6
	})
}
