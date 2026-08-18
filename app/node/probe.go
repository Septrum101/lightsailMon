package node

import (
	"errors"
	"net"
	"strconv"
	"time"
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

	d, conn, err := dialWithRetry(n.Network, addr+":"+strconv.Itoa(n.port), n.Timeout, 3, 5*time.Second)
	if err != nil {
		return 0, err
	}
	defer conn.Close()

	return d, err
}

// IsBlock reports whether the node is unreachable (its IP is likely blocked).
func (n *Node) IsBlock() bool {
	delay, err := n.checkConnection()
	if err != nil {
		blocked := false
		if pathErr, ok := errors.AsType[*net.OpError](err); ok && pathErr.Addr != nil {
			blocked = true
		}
		n.Logger.Errorf("after 3 attempts, last error: %s (blocked=%t)", err, blocked)
		return blocked
	}

	n.Logger.Infof("Tcping: %d ms", delay)
	return false
}

func dialWithRetry(network, address string, timeout time.Duration, maxRetries int, delay time.Duration) (int64, net.Conn, error) {
	var err error
	var conn net.Conn

	for range maxRetries {
		start := time.Now()
		conn, err = net.DialTimeout(network, address, timeout)
		if err == nil {
			return time.Since(start).Milliseconds(), conn, nil
		}

		// sleep for a while before trying again
		time.Sleep(delay)
	}

	return 0, nil, err
}
