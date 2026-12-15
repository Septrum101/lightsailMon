package node

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/lightsail"
	"github.com/sirupsen/logrus"
)

// newFakeLightsail returns a node whose Lightsail client talks to handler.
func newFakeLightsail(t *testing.T, handler http.HandlerFunc) *Node {
	t.Helper()

	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	cfg := aws.Config{
		Region:      "ap-northeast-1",
		Credentials: credentials.NewStaticCredentialsProvider("test", "test", ""),
	}
	svc := lightsail.NewFromConfig(cfg, func(o *lightsail.Options) {
		o.BaseEndpoint = aws.String(srv.URL)
	})

	return &Node{
		Svc:    svc,
		Logger: logrus.New().WithField("test", true),
		name:   "inst",
		ctx:    context.Background(),
	}
}

// writeInstance answers a GetInstance call with the given instance document.
func writeInstance(w http.ResponseWriter, instance string) {
	w.Header().Set("Content-Type", "application/x-amz-json-1.1")
	_, _ = w.Write([]byte(`{"instance":` + instance + `}`))
}

func TestReadIpWaitsForAssignedAddress(t *testing.T) {
	var hits atomic.Int32
	var assigned atomic.Bool
	n := newFakeLightsail(t, func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		if assigned.Load() {
			writeInstance(w, `{"name":"inst","publicIpAddress":"203.0.113.7"}`)
			return
		}
		writeInstance(w, `{"name":"inst","publicIpAddress":""}`)
	})
	n.ip = "192.0.2.1"

	if err := n.readIp("ipv4"); err == nil {
		t.Fatal("expected an error while no public address is assigned")
	}
	if n.ip != "192.0.2.1" {
		t.Fatalf("ip changed to %q before the address was assigned", n.ip)
	}

	assigned.Store(true)
	if err := n.readIp("ipv4"); err != nil {
		t.Fatal(err)
	}
	if n.ip != "203.0.113.7" {
		t.Fatalf("ip = %q, want 203.0.113.7", n.ip)
	}
	if hits.Load() != 2 {
		t.Fatalf("expected 2 GetInstance calls, got %d", hits.Load())
	}
}

func TestReadIpIpv6(t *testing.T) {
	var withAddress atomic.Bool
	n := newFakeLightsail(t, func(w http.ResponseWriter, _ *http.Request) {
		if withAddress.Load() {
			writeInstance(w, `{"ipAddressType":"dualstack","ipv6Addresses":["2001:db8::1"]}`)
			return
		}
		writeInstance(w, `{"ipAddressType":"dualstack","ipv6Addresses":[]}`)
	})

	if err := n.readIp("ipv6"); err == nil {
		t.Fatal("expected an error while no ipv6 address is assigned")
	}

	withAddress.Store(true)
	if err := n.readIp("ipv6"); err != nil {
		t.Fatal(err)
	}
	if n.ip != "2001:db8::1" {
		t.Fatalf("ip = %q, want 2001:db8::1", n.ip)
	}
}

func TestReadIpRejectsUnsupportedType(t *testing.T) {
	n := newFakeLightsail(t, func(w http.ResponseWriter, _ *http.Request) {
		writeInstance(w, `{"publicIpAddress":"203.0.113.7"}`)
	})
	if err := n.readIp("ipv5"); err == nil {
		t.Fatal("expected an error for an unsupported ip type")
	}
	if n.ip != "" {
		t.Fatalf("ip = %q, want it untouched", n.ip)
	}
}

func TestSetIpPollsUntilAddressAssigned(t *testing.T) {
	var hits atomic.Int32
	n := newFakeLightsail(t, func(w http.ResponseWriter, _ *http.Request) {
		if hits.Add(1) == 1 {
			writeInstance(w, `{"publicIpAddress":""}`)
			return
		}
		writeInstance(w, `{"publicIpAddress":"203.0.113.7"}`)
	})

	start := time.Now()
	if err := n.setIp("ipv4"); err != nil {
		t.Fatal(err)
	}
	if n.ip != "203.0.113.7" {
		t.Fatalf("ip = %q, want 203.0.113.7", n.ip)
	}
	if hits.Load() != 2 {
		t.Fatalf("expected 2 GetInstance calls, got %d", hits.Load())
	}
	// The second poll only comes after the jittered base delay.
	if waited := time.Since(start); waited < readyBaseDelay/2 {
		t.Fatalf("polled again after only %v", waited)
	}
}

func TestSetIpStopsPollingWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var hits atomic.Int32
	n := newFakeLightsail(t, func(w http.ResponseWriter, _ *http.Request) {
		writeInstance(w, `{"publicIpAddress":""}`)
		if hits.Add(1) == 2 {
			cancel()
		}
	})
	n.ctx, n.ip = ctx, "192.0.2.1"

	if err := n.setIp("ipv4"); err != context.Canceled {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if n.ip != "192.0.2.1" {
		t.Fatalf("ip = %q, want the old address kept", n.ip)
	}
	if hits.Load() != 2 {
		t.Fatalf("expected the poll to stop after 2 calls, got %d", hits.Load())
	}
}
