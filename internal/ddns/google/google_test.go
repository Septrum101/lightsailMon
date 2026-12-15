package google

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestUnchangedIPIsNotAnErrorAndSkipsRequest(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("good 203.0.113.7"))
	}))
	defer srv.Close()

	g, err := New(map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	g.client.SetBaseURL(srv.URL)

	cases := []struct {
		network string
		ip      string
	}{
		{"tcp4", "203.0.113.7"},
		{"tcp6", "2001:db8::1"},
	}
	for _, c := range cases {
		if err := g.AddUpdateDomainRecords(c.network, "subdomain.yourdomain.com", c.ip); err != nil {
			t.Fatalf("%s: first update: %v", c.network, err)
		}
		if err := g.AddUpdateDomainRecords(c.network, "subdomain.yourdomain.com", c.ip); err != nil {
			t.Fatalf("%s: unchanged IP must not be an error, got %v", c.network, err)
		}
	}

	if hits.Load() != int32(len(cases)) {
		t.Fatalf("expected %d requests, got %d", len(cases), hits.Load())
	}
}

func TestClientHasTimeout(t *testing.T) {
	g, err := New(map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	if g.client.GetClient().Timeout != apiTimeout {
		t.Fatalf("timeout = %v, want %v", g.client.GetClient().Timeout, apiTimeout)
	}
}

func TestRejectsEmptyIP(t *testing.T) {
	g, err := New(map[string]string{
		"googledomain_username": "username",
		"googledomain_password": "password",
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := g.AddUpdateDomainRecords("tcp4", "subdomain.yourdomain.com", ""); err == nil {
		t.Error("expected error for empty IP address")
	}
}

func TestEmptyCache(t *testing.T) {
	g, err := New(map[string]string{})
	if err != nil {
		t.Fatal(err)
	}

	for _, recordType := range []string{"A", "AAAA"} {
		got, err := g.GetDomainRecords(recordType, "subdomain.yourdomain.com")
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", recordType, err)
		}
		if len(got) != 0 {
			t.Errorf("%s: expected empty map, got %v", recordType, got)
		}
	}
}
