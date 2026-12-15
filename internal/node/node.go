// Package node monitors one address of a Lightsail instance: it probes the
// address, rotates it when blocked, and keeps its DNS record pointing at it.
package node

import (
	"context"
	"log/slog"
	"time"

	"github.com/Septrum101/lightsailMon/internal/ddns"
	"github.com/Septrum101/lightsailMon/internal/ipfamily"
	"github.com/Septrum101/lightsailMon/internal/notify"
)

const (
	// failureNotifyCooldown limits repeated failure notifications per node.
	failureNotifyCooldown = time.Hour

	// defaultProbeTimeout is how long a dial gets when the config sets no
	// timeout.
	defaultProbeTimeout = 5 * time.Second
)

// Instance is the Lightsail instance a node monitors an address of.
type Instance interface {
	Name() string
	Region() string
	// Address returns the instance's address of the family as last read,
	// or "" when it has none.
	Address(f ipfamily.Family) string
	// Resolve makes sure the instance has an address of the family and
	// returns it.
	Resolve(ctx context.Context, f ipfamily.Family) (string, error)
	// Rotate switches in a new address of the family and returns it once
	// it is assigned.
	Rotate(ctx context.Context, f ipfamily.Family) (string, error)
}

// Options wires a node's collaborators; a nil DDNS provider or notifier
// turns that feature off.
type Options struct {
	DDNS         ddns.Provider
	Notifier     notify.Sender
	ProbeTimeout time.Duration
	// Logger receives the node's lines; nil means slog's default logger.
	Logger *slog.Logger
}

// Node is one address, IPv4 or IPv6, of an instance: probed on a port and
// published under a domain.
type Node struct {
	Family ipfamily.Family
	Logger *slog.Logger

	instance Instance
	port     int
	domain   string
	timeout  time.Duration
	ddns     ddns.Provider
	notifier notify.Sender
	ctx      context.Context

	lastIP         string    // the address the user was last told about
	lastFailNotify time.Time // when the user was last told about a failure
}

// New returns the node for the instance's address of the family, reached on
// port and published under domain.
func New(ctx context.Context, inst Instance, family ipfamily.Family, domain string, port int, opt Options) *Node {
	if opt.ProbeTimeout <= 0 {
		opt.ProbeTimeout = defaultProbeTimeout
	}
	logger := opt.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Node{
		Family: family,
		Logger: logger.With(
			"instance", inst.Name(),
			"region", inst.Region(),
			"network", family,
			"domain", domain,
		),
		instance: inst,
		port:     port,
		domain:   domain,
		timeout:  opt.ProbeTimeout,
		ddns:     opt.DDNS,
		notifier: opt.Notifier,
		ctx:      ctx,
	}
}

// Instance returns the instance the node monitors an address of.
func (n *Node) Instance() Instance {
	return n.instance
}

// Address returns the node's address, or "" while none is known.
func (n *Node) Address() string {
	return n.instance.Address(n.Family)
}
