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

	// probeBaseDelay and probeMaxDelay back off between the dial attempts.
	probeBaseDelay = 2 * time.Second
	probeMaxDelay  = 8 * time.Second
)

// checkConnection probes the node's public address/port with retries.
func (n *Node) checkConnection() (int64, error) {
	if n.ip == "" {
		return 0, errors.New("node has no valid IP resolved")
	}

	addr := n.ip
	if n.Network == "tcp6" {
		addr = "[" + n.ip + "]"
	}

	d, conn, err := dialWithRetry(n.ctx, n.Network, addr+":"+strconv.Itoa(n.port), n.Timeout)
	if err != nil {
		return 0, err
	}
	defer conn.Close()

	return d, err
}

// IsBlocked reports whether the node is unreachable (its IP is likely blocked).
func (n *Node) IsBlocked() bool {
	delay, err := n.checkConnection()
	if err != nil {
		blocked := false
		if pathErr, ok := errors.AsType[*net.OpError](err); ok && pathErr.Addr != nil {
			blocked = true
		}
		n.Logger.Errorf("after %d attempts, last error: %s (blocked=%t)", probeAttempts, err, blocked)
		return blocked
	}

	n.Logger.Infof("Tcping: %d ms", delay)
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
