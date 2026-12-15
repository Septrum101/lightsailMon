package monitor

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/lightsail"
	"github.com/go-resty/resty/v2"
	"github.com/robfig/cron/v3"
	log "github.com/sirupsen/logrus"

	"github.com/Septrum101/lightsailMon/internal/config"
	"github.com/Septrum101/lightsailMon/internal/node"
)

const (
	awsCallTimeout  = 10 * time.Second
	shutdownTimeout = 15 * time.Second

	// The connectivity gate is retried with short waits so a momentary blip
	// doesn't skip the whole cycle.
	gateRetries    = 2
	gateMinBackoff = time.Second
	gateMaxBackoff = 3 * time.Second
)

type Service struct {
	conf     *config.Config
	svcCache map[string]*lightsail.Client
	nodes    []*node.Node
	cron     *cron.Cron
	wg       sync.WaitGroup
	cli4     *resty.Client
	cli6     *resty.Client
	ctx      context.Context
	cancel   context.CancelFunc
	mu       sync.Mutex
	closed   bool
	internal int
	timeout  int
	worker   chan bool
	isIpv6   bool
}

func New(c *config.Config) *Service {
	s := &Service{
		conf:     c,
		cron:     cron.New(),
		internal: c.Internal,
		timeout:  c.Timeout,
		worker:   make(chan bool, c.Concurrent),
		svcCache: make(map[string]*lightsail.Client),
	}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	s.cli4 = newConnectivityClient("tcp4", c.Timeout)
	s.cli6 = newConnectivityClient("tcp6", c.Timeout)

	// init log level
	if l, err := log.ParseLevel(c.LogLevel); err != nil {
		log.Panic(err)
	} else {
		log.SetLevel(l)
		if l == log.DebugLevel {
			log.SetReportCaller(true)
		}
	}

	isNotify := c.Notify != nil && c.Notify.Enable
	isDDNS := c.DDNS != nil && c.DDNS.Enable

	ddnsStatus := "off"
	if isDDNS {
		ddnsStatus = strings.Title(c.DDNS.Provider)
	}
	notifierStatus := "off"
	if isNotify {
		notifierStatus = strings.Title(c.Notify.Provider)
	}
	fmt.Printf("Log level: %s, Concurrent: %d, DDNS: %s, Notifier: %s, IPv6: %t\n", c.LogLevel, c.Concurrent,
		ddnsStatus, notifierStatus, c.Ipv6)

	nodes := s.buildNodes(isNotify, isDDNS)
	if len(nodes) == 0 {
		log.Panic("no valid node")
	}
	s.nodes = nodes

	return s
}

// newConnectivityClient returns a resty client pinned to the given network. It
// retries transport errors and any status the connectivity gate treats as a
// failure.
func newConnectivityClient(network string, timeout int) *resty.Client {
	dialer := &net.Dialer{}
	client := resty.New().SetTimeout(time.Duration(timeout) * time.Second)
	client.SetTransport(&http.Transport{
		DialContext: func(ctx context.Context, _ string, addr string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, addr)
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
	if _, err := s.cron.AddJob(fmt.Sprintf("@every %ds", s.internal),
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
	case s.worker <- true:
		return true
	case <-s.ctx.Done():
		return false
	}
}

func (s *Service) Run() {
	// check local network connectivity
	if !s.checkIpv4() {
		return
	}

	if s.conf.Ipv6 && s.checkIpv6() {
		s.isIpv6 = true
	} else {
		s.isIpv6 = false
	}

	s.changeNodeIps(s.getBlockNodes())
}
