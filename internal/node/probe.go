package node

import (
	"context"
	"errors"
	"net"
	"strconv"
	"time"

	"github.com/Septrum101/lightsailMon/internal/backoff"
)

const (
	// probeAttempts is how often the node port is dialed before it counts as blocked.
	probeAttempts = 4
)

// probeBaseDelay and probeMaxDelay back off between the dial attempts.
var (
	probeBaseDelay = 2 * time.Second
	probeMaxDelay  = 8 * time.Second
)

// SpeedUpProbes makes the waits between the dial attempts negligible and
// returns a function that restores them. It is for tests in other packages.
func SpeedUpProbes() (restore func()) {
	base, max := probeBaseDelay, probeMaxDelay
	probeBaseDelay, probeMaxDelay = time.Millisecond, 2*time.Millisecond
	return func() {
		probeBaseDelay, probeMaxDelay = base, max
	}
}

// probe dials the node's address and port with retries and returns how long
// connecting took, in milliseconds. Nothing is dialed while no address
// is known.
func (n *Node) probe() (int64, error) {
	ip := n.Address()
	if ip == "" {
		return 0, errors.New("node has no valid IP resolved")
	}

	// JoinHostPort brackets an IPv6 address, which a dial address needs.
	d, conn, err := dialWithRetry(n.ctx, string(n.Family), net.JoinHostPort(ip, strconv.Itoa(n.port)), n.timeout)
	if err != nil {
		return 0, err
	}
	defer conn.Close()

	return d, nil
}

// IsBlocked reports whether the node is unreachable (its IP is likely blocked).
func (n *Node) IsBlocked() bool {
	delay, err := n.probe()
	if err == nil {
		n.Logger.Info("reachable", "ms", delay)
		return false
	}
	// A cancelled probe says nothing about the node.
	if n.ctx.Err() != nil {
		return false
	}

	// A dial that failed with an address says nothing answered, so the
	// address is likely blocked. Any other failure does not.
	if pathErr, ok := errors.AsType[*net.OpError](err); ok && pathErr.Addr != nil {
		n.Logger.Warn("unreachable", "attempts", probeAttempts, "err", err)
		return true
	}
	n.Logger.Error("probe failed", "attempts", probeAttempts, "err", err)
	return false
}

// dialWithRetry dials address until it connects or the attempts run out,
// backing off in between. It returns the connect delay on success, and
// ctx.Err() rather than a dial error once ctx is done.
func dialWithRetry(ctx context.Context, network, address string, timeout time.Duration) (int64, net.Conn, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	var conn net.Conn
	var delay int64

	err := backoff.Retry(ctx, probeAttempts, probeBaseDelay, probeMaxDelay, func(_ int) error {
		dialer := net.Dialer{Timeout: timeout}
		start := time.Now()
		c, err := dialer.DialContext(ctx, network, address)
		if err != nil {
			return err
		}
		conn, delay = c, time.Since(start).Milliseconds()
		return nil
	})
	if err != nil {
		// A cancelled probe says nothing about the node.
		if ctxErr := ctx.Err(); ctxErr != nil {
			err = ctxErr
		}
		return 0, nil, err
	}

	return delay, conn, nil
}
