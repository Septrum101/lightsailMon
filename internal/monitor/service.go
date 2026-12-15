// Package monitor runs the checks: every Interval it probes all nodes and
// rotates the addresses of those that are blocked.
package monitor

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/go-resty/resty/v2"
	"github.com/robfig/cron/v3"
	"log/slog"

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
	cfg   *config.Config
	nodes []*node.Node
	// client is behind every node: the one that allocates and releases the
	// managed static IP when the node's IPv4 is rotated.
	client map[*node.Node]staticIPClient
	cron   *cron.Cron
	wg     sync.WaitGroup
	// http reaches the internet over one address family each, for the
	// connectivity checks.
	http   map[ipfamily.Family]*resty.Client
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
	level, err := config.ParseLogLevel(cfg.LogLevel)
	if err != nil {
		return nil, fmt.Errorf("log level: %w", err)
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level:     level,
		AddSource: level <= slog.LevelDebug,
	})))

	s := &Service{
		cfg:    cfg,
		cron:   cron.New(),
		http:   map[ipfamily.Family]*resty.Client{},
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
	fmt.Printf("Log level: %s, Concurrent: %d, DDNS: %s, Notifier: %s, IPv6: %t\n", cfg.LogLevel, cfg.Concurrent,
		ddns, notifier, cfg.IPv6)

	nodes, err := s.buildNodes()
	if err != nil {
		s.cancel()
		return nil, err
	}
	s.nodes = nodes
	return s, nil
}

// Start runs the first check right away, then one every Interval.
func (s *Service) Start() error {
	slog.Info("Initial connection test..")
	s.Check()

	// cron check
	if _, err := s.cron.AddJob(fmt.Sprintf("@every %ds", s.cfg.Interval),
		cron.NewChain(cron.SkipIfStillRunning(cron.DefaultLogger)).Then(cron.FuncJob(s.Check))); err != nil {
		return fmt.Errorf("schedule the checks: %w", err)
	}

	s.cron.Start()
	slog.Warn(config.AppName + " Started")
	return nil
}

func (s *Service) Close() {
	slog.Info(config.AppName + " Closing..")

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.mu.Unlock()
	s.cancel()

	entry := s.cron.Entries()
	for i := range entry {
		s.cron.Remove(entry[i].ID)
	}
	s.cron.Stop()

	// wait for in-flight work to finish, bounded
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(shutdownTimeout):
		slog.Warn(config.AppName + " timeout waiting for in-flight tasks to stop")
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
	hasIPv6 := s.cfg.IPv6 && s.hostOnline(ipfamily.IPv6)

	s.renew(s.blockedNodes(hasIPv6))
}
