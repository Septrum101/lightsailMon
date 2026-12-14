package node

import (
	"context"
	"testing"

	"github.com/sirupsen/logrus"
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
