// Package monitor runs the checks: every Interval it probes all nodes and
// rotates the addresses of those that are blocked.
package monitor

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/go-resty/resty/v2"
	"github.com/robfig/cron/v3"
	log "github.com/sirupsen/logrus"

	"github.com/Septrum101/lightsailMon/internal/config"
	"github.com/Septrum101/lightsailMon/internal/ipfamily"
	"github.com/Septrum101/lightsailMon/internal/lightsail"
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
	// client is the Lightsail client, a region with its credentials, behind
	// each node.
	client map[*node.Node]*lightsail.Client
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
	level, err := log.ParseLevel(cfg.LogLevel)
	if err != nil {
		return nil, fmt.Errorf("log level: %w", err)
	}
	log.SetLevel(level)
	if level == log.DebugLevel {
		log.SetReportCaller(true)
	}

	s := &Service{
		cfg:  cfg,
		cron: cron.New(),
		http: map[ipfamily.Family]*resty.Client{
			ipfamily.IPv4: newConnectivityClient(ipfamily.IPv4, cfg.Timeout),
			ipfamily.IPv6: newConnectivityClient(ipfamily.IPv6, cfg.Timeout),
		},
		worker: make(chan struct{}, cfg.Concurrent),
		client: map[*node.Node]*lightsail.Client{},
	}
	s.ctx, s.cancel = context.WithCancel(context.Background())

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

// newConnectivityClient returns a resty client pinned to the family. It
// retries transport errors and any status the connectivity gate treats as a
// failure.
func newConnectivityClient(f ipfamily.Family, timeout int) *resty.Client {
	dialer := &net.Dialer{}
	client := resty.New().SetTimeout(time.Duration(timeout) * time.Second)
	client.SetTransport(&http.Transport{
		DialContext: func(ctx context.Context, _ string, addr string) (net.Conn, error) {
			return dialer.DialContext(ctx, string(f), addr)
		},
	})
	return client.
		SetRetryCount(gateRetries).
		SetRetryWaitTime(gateMinBackoff).
		SetRetryMaxWaitTime(gateMaxBackoff).
		// A retry condition replaces resty's default of retrying transport
		// errors only, so those are retried here explicitly.
		AddRetryCondition(func(resp *resty.Response, err error) bool {
			return err != nil || resp.StatusCode() > 299
		})
}

func (s *Service) Start() {
	// On init start, do once check
	log.Info("Initial connection test..")
	s.Run()

	// cron check
	if _, err := s.cron.AddJob(fmt.Sprintf("@every %ds", s.cfg.Interval),
		cron.NewChain(cron.SkipIfStillRunning(cron.DefaultLogger)).Then(s)); err != nil {
		log.Panic(err)
	}

	s.cron.Start()
	log.Warnln(config.AppName, "Started")
}

func (s *Service) Close() {
	log.Infoln(config.AppName, "Closing..")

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
		log.Warnln(config.AppName, "timeout waiting for in-flight tasks to stop")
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

// Run is one check: the connectivity gate, then every node, then the
// rotations. Start runs it once and the cron every Interval.
func (s *Service) Run() {
	// check local network connectivity
	if !s.checkIpv4() {
		return
	}
	hasIPv6 := s.cfg.IPv6 && s.checkIpv6()

	s.renew(s.blockedNodes(hasIPv6))
}
