package node

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/Septrum101/lightsailMon/internal/ipfamily"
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
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	// The first retry would only come after a second, so the wait was cut short.
	if waited := time.Since(start); waited >= probeBaseDelay/2 {
		t.Fatalf("cancellation was not honoured, waited %v", waited)
	}
}

func TestProbeDialsAnIPv6Address(t *testing.T) {
	l, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("no IPv6 loopback here: %v", err)
	}
	defer l.Close()

	// An IPv6 address has to be bracketed to form a dial address.
	inst := &fakeInstance{addresses: map[ipfamily.Family]string{ipfamily.IPv6: "::1"}}
	n := New(context.Background(), inst, ipfamily.IPv6, "v6.test.com", l.Addr().(*net.TCPAddr).Port, Options{ProbeTimeout: time.Second})

	if _, err := n.probe(); err != nil {
		t.Fatalf("expected the IPv6 node to connect, got %v", err)
	}
}

func TestProbeWithoutAddressDoesNotDial(t *testing.T) {
	n := newTestNode(context.Background(), &fakeInstance{})

	if _, err := n.probe(); err == nil {
		t.Fatal("expected an error while the node has no address")
	}
}

func TestIsBlockedIgnoresACancelledProbe(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	inst := &fakeInstance{addresses: map[ipfamily.Family]string{ipfamily.IPv4: "127.0.0.1"}}
	n := newTestNode(ctx, inst)
	n.port = 1
	if n.IsBlocked() {
		t.Fatal("a cancelled probe must not count as blocked")
	}
}
