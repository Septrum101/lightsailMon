package node

import (
	"context"
	"errors"
	"testing"
	"time"
)

var errWrite = errors.New("ddns write failed")

// fakeDdns fails the first fail writes with errWrite and records every call.
type fakeDdns struct {
	fail   int
	calls  int
	onCall func()
}

func (f *fakeDdns) AddUpdateDomainRecords(_ string, _ string, _ string) error {
	f.calls++
	if f.onCall != nil {
		f.onCall()
	}
	if f.calls <= f.fail {
		return errWrite
	}
	return nil
}

func (f *fakeDdns) GetDomainRecords(_ string, _ string) (map[string]bool, error) {
	return nil, nil
}

func TestUpdateDomainRetriesFailedWrite(t *testing.T) {
	ddns := &fakeDdns{fail: 1}
	n := newTestNode()
	n.DdnsClient = ddns

	start := time.Now()
	if err := n.updateDomain(); err != nil {
		t.Fatal(err)
	}
	if ddns.calls != 2 {
		t.Fatalf("expected 2 writes, got %d", ddns.calls)
	}
	// The retry only comes after the jittered base delay.
	if waited := time.Since(start); waited < ddnsBaseDelay/2 {
		t.Fatalf("retried after only %v", waited)
	}
}

func TestUpdateDomainStopsRetryingWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ddns := &fakeDdns{fail: 100}
	ddns.onCall = func() {
		if ddns.calls == 2 {
			cancel()
		}
	}
	n := newTestNode()
	n.DdnsClient, n.ctx = ddns, ctx

	if err := n.updateDomain(); err != context.Canceled {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if ddns.calls != 2 {
		t.Fatalf("expected the retries to stop after 2 writes, got %d", ddns.calls)
	}
}

func TestUpdateDomainWithoutClient(t *testing.T) {
	n := newTestNode()
	if err := n.updateDomain(); err == nil {
		t.Fatal("expected an error without a DDNS client")
	}
}
