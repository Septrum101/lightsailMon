package node

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Septrum101/lightsailMon/internal/ipfamily"
)

var errWrite = errors.New("ddns write failed")

// synced is one DNS sync a test provider was asked for.
type synced struct {
	recordType string
	name       string
	ip         string
}

// fakeDdns fails the first fail syncs with errWrite and records every sync.
type fakeDdns struct {
	fail   int
	calls  int
	got    []synced
	onCall func()
}

func (f *fakeDdns) Sync(_ context.Context, recordType string, name string, ip string) error {
	f.calls++
	f.got = append(f.got, synced{recordType: recordType, name: name, ip: ip})
	if f.onCall != nil {
		f.onCall()
	}
	if f.calls <= f.fail {
		return errWrite
	}
	return nil
}

// last returns the latest sync asked for.
func (f *fakeDdns) last() synced {
	if len(f.got) == 0 {
		return synced{}
	}
	return f.got[len(f.got)-1]
}

func TestSyncDNSRetriesAFailedSync(t *testing.T) {
	ddns := &fakeDdns{fail: 1}
	inst := &fakeInstance{addresses: map[ipfamily.Family]string{ipfamily.IPv4: "203.0.113.7"}}
	n := newTestNode(context.Background(), inst)
	n.ddns = ddns

	start := time.Now()
	if err := n.SyncDNS(); err != nil {
		t.Fatal(err)
	}
	if ddns.calls != 2 {
		t.Fatalf("expected 2 syncs, got %d", ddns.calls)
	}
	// The retry only comes after the jittered base delay.
	if waited := time.Since(start); waited < ddnsBaseDelay/2 {
		t.Fatalf("retried after only %v", waited)
	}
}

func TestSyncDNSStopsRetryingWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ddns := &fakeDdns{fail: 100}
	ddns.onCall = func() {
		if ddns.calls == 2 {
			cancel()
		}
	}
	n := newTestNode(ctx, &fakeInstance{addresses: map[ipfamily.Family]string{ipfamily.IPv4: "192.0.2.1"}})
	n.ddns = ddns

	if err := n.SyncDNS(); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if ddns.calls != 2 {
		t.Fatalf("expected the retries to stop after 2 syncs, got %d", ddns.calls)
	}
}

func TestSyncDNSWithoutProviderIsANoop(t *testing.T) {
	n := newTestNode(context.Background(), &fakeInstance{})

	if err := n.SyncDNS(); err != nil {
		t.Fatalf("without a provider there is nothing to do, got %v", err)
	}
}

func TestSyncDNSWithoutAddressIsNotAskedFor(t *testing.T) {
	ddns := &fakeDdns{}
	n := newTestNode(context.Background(), &fakeInstance{})
	n.ddns = ddns

	if err := n.SyncDNS(); err == nil {
		t.Fatal("expected an error while the node has no address")
	}
	if ddns.calls != 0 {
		t.Fatalf("expected no sync, got %d", ddns.calls)
	}
}

func TestSyncDNSUsesTheFamilyRecordTypeAndTheNodesDomain(t *testing.T) {
	ddns := &fakeDdns{}
	inst := &fakeInstance{addresses: map[ipfamily.Family]string{ipfamily.IPv6: "2001:db8::1"}}
	n := New(context.Background(), inst, ipfamily.IPv6, "v6.test.com", 8080, Options{DDNS: ddns})

	if err := n.SyncDNS(); err != nil {
		t.Fatal(err)
	}
	want := synced{recordType: "AAAA", name: "v6.test.com", ip: "2001:db8::1"}
	if got := ddns.last(); got != want {
		t.Fatalf("DNS sync = %v, want %v", got, want)
	}
}
