package node

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Septrum101/lightsailMon/internal/ipfamily"
	"github.com/Septrum101/lightsailMon/internal/lightsail"
)

// fakeInstance is the instance a test node watches: it hands out its
// addresses and records what it is asked to do.
type fakeInstance struct {
	addresses map[ipfamily.Family]string
	rotations int
	rotateErr error
}

func (f *fakeInstance) Name() string   { return "inst" }
func (f *fakeInstance) Region() string { return "ap-northeast-1" }

func (f *fakeInstance) Address(family ipfamily.Family) string {
	return f.addresses[family]
}

func (f *fakeInstance) Resolve(_ context.Context, family ipfamily.Family) (string, error) {
	return f.Address(family), nil
}

func (f *fakeInstance) Rotate(_ context.Context, family ipfamily.Family) (string, error) {
	f.rotations++
	if f.rotateErr != nil {
		return "", f.rotateErr
	}
	return f.Address(family), nil
}

// fakeNotifier collects the notifications it is asked to send.
type fakeNotifier struct {
	sent []string
}

func (f *fakeNotifier) Send(_ context.Context, title string, content string) error {
	f.sent = append(f.sent, title+" | "+content)
	return nil
}

// newTestNode returns an IPv4 node on a fake instance, without a notifier.
func newTestNode(ctx context.Context, inst Instance) *Node {
	return New(ctx, inst, ipfamily.IPv4, "node.test.com", 8080, Options{ProbeTimeout: time.Second})
}

func TestResolveIsANoopOnceTheAddressIsKnown(t *testing.T) {
	inst := &fakeInstance{addresses: map[ipfamily.Family]string{ipfamily.IPv4: "203.0.113.7"}}
	n := newTestNode(context.Background(), inst)

	if err := n.Resolve(); err != nil {
		t.Fatal(err)
	}
	// The instance was not asked again; the fake fails when it is.
	if inst.rotations != 0 || n.Address() != "203.0.113.7" {
		t.Fatalf("address = %q, want the known one kept", n.Address())
	}
}

func TestResolveReportsAMissingAddress(t *testing.T) {
	inst := &fakeInstance{}
	n := newTestNode(context.Background(), inst)

	// The fake instance has no IPv4 and does not fail: the node simply
	// stays without one, so the next cycle asks again.
	if n.Address() != "" {
		t.Fatalf("address = %q, want none", n.Address())
	}
	if err := n.Resolve(); err != nil {
		t.Fatal(err)
	}
	if n.Address() != "" {
		t.Fatalf("address = %q, want none", n.Address())
	}
}

func TestRenewRotatesUntilReachable(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	inst := &fakeInstance{addresses: map[ipfamily.Family]string{ipfamily.IPv4: "127.0.0.1"}}
	notifier := &fakeNotifier{}
	// The rotated address is the listener's, so the post check answers.
	n := New(context.Background(), inst, ipfamily.IPv4, "node.test.com", l.Addr().(*net.TCPAddr).Port, Options{
		Notifier:     notifier,
		ProbeTimeout: time.Second,
	})

	n.Renew()

	if inst.rotations != 1 {
		t.Fatalf("rotations = %d, want 1", inst.rotations)
	}
	want := "node.test.com(tcp4) | IP changed: 127.0.0.1"
	if !slices.Equal(notifier.sent, []string{want}) {
		t.Fatalf("notifications = %q, want [%q]", notifier.sent, want)
	}
}

func TestRenewGivesUpAfterThreeRotations(t *testing.T) {
	inst := &fakeInstance{rotateErr: errors.New("no new address assigned")}
	notifier := &fakeNotifier{}
	n := newTestNode(context.Background(), inst)
	n.notifier = notifier

	n.Renew()

	if inst.rotations != renewAttempts {
		t.Fatalf("rotations = %d, want %d", inst.rotations, renewAttempts)
	}
	want := "node.test.com(tcp4) | [node.test.com] Connection block after IP refresh 3 times"
	if !slices.Equal(notifier.sent, []string{want}) {
		t.Fatalf("notifications = %q, want [%q]", notifier.sent, want)
	}
}

func TestRenewOnAnIPv6OnlyInstanceOnlyNotifies(t *testing.T) {
	inst := &fakeInstance{
		addresses: map[ipfamily.Family]string{ipfamily.IPv6: "2001:db8::1"},
		rotateErr: fmt.Errorf("rotate: %w", lightsail.ErrNotRotatable),
	}
	notifier := &fakeNotifier{}
	n := New(context.Background(), inst, ipfamily.IPv6, "v6.test.com", 8080, Options{Notifier: notifier})

	n.Renew()

	if inst.rotations != 1 {
		t.Fatalf("rotations = %d, want the single refused one", inst.rotations)
	}
	if len(notifier.sent) != 1 || !strings.Contains(notifier.sent[0], "IP not refreshed") {
		t.Fatalf("notifications = %q, want one saying the IP was not refreshed", notifier.sent)
	}
	if !strings.HasPrefix(notifier.sent[0], "v6.test.com(tcp6) | ") {
		t.Errorf("notification = %q, want the node's own domain in the title", notifier.sent[0])
	}
}

func TestRenewStopsQuietlyWhenShutDown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	inst := &fakeInstance{addresses: map[ipfamily.Family]string{ipfamily.IPv4: "127.0.0.1"}}
	notifier := &fakeNotifier{}
	ddns := &fakeDdns{}
	n := newTestNode(ctx, inst)
	n.notifier, n.ddns = notifier, ddns

	cancel()
	n.Renew()

	// Nothing is settled when the service goes away mid-renewal.
	if inst.rotations != 1 || len(notifier.sent) != 0 || ddns.calls != 0 {
		t.Fatalf("rotations = %d, notifications = %q, DNS syncs = %d; want one rotation and nothing published",
			inst.rotations, notifier.sent, ddns.calls)
	}
}

func TestRenewSyncsDNSAfterGivingUp(t *testing.T) {
	inst := &fakeInstance{
		addresses: map[ipfamily.Family]string{ipfamily.IPv4: "192.0.2.1"},
		rotateErr: errors.New("no new address assigned"),
	}
	ddns := &fakeDdns{}
	n := newTestNode(context.Background(), inst)
	n.ddns = ddns

	n.Renew()

	// The address may still have moved on, so the record follows it.
	if want := (synced{recordType: "A", name: "node.test.com", ip: "192.0.2.1"}); ddns.last() != want {
		t.Fatalf("DNS sync = %v, want %v", ddns.last(), want)
	}
}

func TestNotifyRenewedSkipsAKnownAddress(t *testing.T) {
	inst := &fakeInstance{addresses: map[ipfamily.Family]string{ipfamily.IPv4: "1.2.3.4"}}
	notifier := &fakeNotifier{}
	n := newTestNode(context.Background(), inst)
	n.notifier = notifier

	if err := n.notifyRenewed(); err != nil {
		t.Fatal(err)
	}
	if got := len(notifier.sent); got != 1 {
		t.Fatalf("expected the first renewal notified, got %d notifications", got)
	}

	// An unchanged address must not be reported again.
	if err := n.notifyRenewed(); err != nil {
		t.Fatal(err)
	}
	if got := len(notifier.sent); got != 1 {
		t.Fatalf("expected the unchanged address skipped, got %d notifications", got)
	}

	inst.addresses[ipfamily.IPv4] = "5.6.7.8"
	if err := n.notifyRenewed(); err != nil {
		t.Fatal(err)
	}
	if got := len(notifier.sent); got != 2 {
		t.Fatalf("expected the new address notified, got %d notifications", got)
	}
}

func TestNotifyFailureHasACooldown(t *testing.T) {
	notifier := &fakeNotifier{}
	n := newTestNode(context.Background(), &fakeInstance{})
	n.notifier = notifier

	if err := n.notifyRenewFailed(); err != nil {
		t.Fatal(err)
	}
	if got := len(notifier.sent); got != 1 {
		t.Fatalf("expected the first failure notified, got %d notifications", got)
	}

	// A repeated failure within the cooldown is skipped.
	if err := n.notifyRenewFailed(); err != nil {
		t.Fatal(err)
	}
	if err := n.notifyNotRotatable(lightsail.ErrNotRotatable); err != nil {
		t.Fatal(err)
	}
	if got := len(notifier.sent); got != 1 {
		t.Fatalf("expected failures within the cooldown skipped, got %d notifications", got)
	}
}
