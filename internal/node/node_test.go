package node

import (
	"context"
	"slices"
	"testing"

	"github.com/sirupsen/logrus"

	cfg "github.com/Septrum101/lightsailMon/internal/config"
)

type fakeNotifier struct {
	calls int
}

func (f *fakeNotifier) Send(_ context.Context, _ string, _ string) error {
	f.calls++
	return nil
}

func newTestNode() *Node {
	return &Node{
		Logger:   logrus.New().WithField("test", true),
		Notifier: &fakeNotifier{},
	}
}

func TestNetworks(t *testing.T) {
	cases := []struct {
		name    string
		network []string
		ipv6    bool
		want    []string
	}{
		{"no network defaults to tcp4", nil, false, []string{"tcp4"}},
		{"empty network defaults to tcp4", []string{}, false, []string{"tcp4"}},
		{"option off", []string{"tcp4"}, false, []string{"tcp4"}},
		{"option adds tcp6", []string{"tcp4"}, true, []string{"tcp4", "tcp6"}},
		{"option without network keeps tcp4", nil, true, []string{"tcp4", "tcp6"}},
		{"option with tcp6 already listed", []string{"tcp4", "tcp6"}, true, []string{"tcp4", "tcp6"}},
		{"ipv6-only network", []string{"tcp6"}, false, []string{"tcp6"}},
	}
	for _, c := range cases {
		got := networks(&cfg.Instance{Network: c.network, IPv6: c.ipv6})
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: networks = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestNetworksLeavesConfigUntouched(t *testing.T) {
	c := &cfg.Instance{Network: []string{"tcp4"}, IPv6: true}

	_ = networks(c)

	if !slices.Equal(c.Network, []string{"tcp4"}) {
		t.Fatalf("config networks changed to %v", c.Network)
	}
}

func TestCheckConnectionEmptyIP(t *testing.T) {
	n := newTestNode()
	n.Network = "tcp4"
	n.port = 12000

	if _, err := n.checkConnection(); err == nil {
		t.Fatal("expected error for empty IP")
	}
}

func TestPushMessageFailureDedup(t *testing.T) {
	n := newTestNode()

	if err := n.pushMessage(false); err != nil {
		t.Fatal(err)
	}
	if got := n.Notifier.(*fakeNotifier).calls; got != 1 {
		t.Fatalf("expected first failure notified, got %d calls", got)
	}

	// repeated failure within cooldown must be skipped
	if err := n.pushMessage(false); err != nil {
		t.Fatal(err)
	}
	if got := n.Notifier.(*fakeNotifier).calls; got != 1 {
		t.Fatalf("expected failure within cooldown skipped, got %d calls", got)
	}
}

func TestPushMessageSuccessDedup(t *testing.T) {
	n := newTestNode()
	n.ip = "1.2.3.4"

	if err := n.pushMessage(true); err != nil {
		t.Fatal(err)
	}
	if got := n.Notifier.(*fakeNotifier).calls; got != 1 {
		t.Fatalf("expected first success notified, got %d calls", got)
	}

	// unchanged IP must not notify again
	if err := n.pushMessage(true); err != nil {
		t.Fatal(err)
	}
	if got := n.Notifier.(*fakeNotifier).calls; got != 1 {
		t.Fatalf("expected unchanged-IP success skipped, got %d calls", got)
	}

	// a new IP notifies again
	n.ip = "5.6.7.8"
	if err := n.pushMessage(true); err != nil {
		t.Fatal(err)
	}
	if got := n.Notifier.(*fakeNotifier).calls; got != 2 {
		t.Fatalf("expected changed-IP success notified, got %d calls", got)
	}
}
