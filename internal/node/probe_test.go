package node

import (
	"context"
	"net"
	"testing"
	"time"
)

// closedPort returns a loopback address nothing listens on.
func closedPort(t *testing.T) string {
	t.Helper()

	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	return addr
}

func TestDialWithRetryConnects(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	delay, conn, err := dialWithRetry(context.Background(), "tcp4", l.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if delay < 0 {
		t.Fatalf("negative delay %d", delay)
	}
}

func TestDialWithRetryReportsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	time.AfterFunc(50*time.Millisecond, cancel)

	start := time.Now()
	_, conn, err := dialWithRetry(ctx, "tcp4", closedPort(t), time.Second)
	if conn != nil {
		conn.Close()
	}
	if err != context.Canceled {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	// The first retry would only come after a second, so the wait was cut short.
	if waited := time.Since(start); waited >= probeBaseDelay/2 {
		t.Fatalf("cancellation was not honoured, waited %v", waited)
	}
}

func TestIsBlockIgnoresCancelledProbe(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	n := newTestNode()
	n.Network, n.ip, n.port, n.ctx = "tcp4", "127.0.0.1", 1, ctx
	if n.IsBlocked() {
		t.Fatal("a cancelled probe must not count as blocked")
	}
}
