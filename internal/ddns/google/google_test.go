package google

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// pushServer answers every push with success and counts the requests.
func pushServer(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("good 203.0.113.7"))
	}))
	t.Cleanup(srv.Close)

	return srv, &hits
}

func newTestGoogle(t *testing.T, srv *httptest.Server) *Google {
	t.Helper()

	g, err := New(map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	g.api = srv.URL + "/nic/update"
	return g
}

// TestSendsTheCredentials covers what a push carries: the account by basic
// authentication, and the address and the name as query parameters.
func TestSendsTheCredentials(t *testing.T) {
	type request struct{ user, pass, path, myip, hostname string }
	seen := make(chan request, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, _ := r.BasicAuth()
		seen <- request{user, pass, r.URL.Path, r.URL.Query().Get("myip"), r.URL.Query().Get("hostname")}
		_, _ = w.Write([]byte("good 203.0.113.7"))
	}))
	defer srv.Close()
	g, err := New(map[string]string{"googledomain_username": "u", "googledomain_password": "p"})
	if err != nil {
		t.Fatal(err)
	}
	g.api = srv.URL + "/nic/update"

	if err := g.Sync(context.Background(), "A", "subdomain.yourdomain.com", "203.0.113.7"); err != nil {
		t.Fatal(err)
	}
	got := <-seen
	if got.user != "u" || got.pass != "p" || got.path != "/nic/update" ||
		got.myip != "203.0.113.7" || got.hostname != "subdomain.yourdomain.com" {
		t.Errorf("the push went as %+v", got)
	}
}

func TestUnchangedIPIsNotAnErrorAndSkipsRequest(t *testing.T) {
	srv, hits := pushServer(t)
	g := newTestGoogle(t, srv)
	ctx := context.Background()

	cases := []struct {
		recordType string
		ip         string
	}{
		{"A", "203.0.113.7"},
		{"AAAA", "2001:db8::1"},
	}
	for _, c := range cases {
		if err := g.Sync(ctx, c.recordType, "subdomain.yourdomain.com", c.ip); err != nil {
			t.Fatalf("%s: first sync: %v", c.recordType, err)
		}
		if err := g.Sync(ctx, c.recordType, "subdomain.yourdomain.com", c.ip); err != nil {
			t.Fatalf("%s: unchanged IP must not be an error, got %v", c.recordType, err)
		}
	}

	if hits.Load() != int32(len(cases)) {
		t.Fatalf("expected %d requests, got %d", len(cases), hits.Load())
	}
}

// TestSyncIsTrackedPerName is the regression test for a cache that held one
// address per record type: with two names the entries pushed each other out
// and every sync sent a request again.
func TestSyncIsTrackedPerName(t *testing.T) {
	srv, hits := pushServer(t)
	g := newTestGoogle(t, srv)
	ctx := context.Background()

	names := []string{"a.yourdomain.com", "b.yourdomain.com"}
	for _, name := range names {
		if err := g.Sync(ctx, "A", name, "203.0.113.7"); err != nil {
			t.Fatal(err)
		}
		if err := g.Sync(ctx, "AAAA", name, "2001:db8::1"); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range names {
		if err := g.Sync(ctx, "A", name, "203.0.113.7"); err != nil {
			t.Fatal(err)
		}
		if err := g.Sync(ctx, "AAAA", name, "2001:db8::1"); err != nil {
			t.Fatal(err)
		}
	}

	if want := int32(2 * len(names)); hits.Load() != want {
		t.Fatalf("expected %d requests, one per name and record type, got %d", want, hits.Load())
	}
}

func TestClientHasTimeout(t *testing.T) {
	g, err := New(map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	if g.client.Timeout() != apiTimeout {
		t.Fatalf("timeout = %v, want %v", g.client.Timeout(), apiTimeout)
	}
}

func TestRejectsEmptyIP(t *testing.T) {
	srv, hits := pushServer(t)
	g := newTestGoogle(t, srv)

	if err := g.Sync(context.Background(), "A", "subdomain.yourdomain.com", ""); err == nil {
		t.Error("expected error for empty IP address")
	}
	if hits.Load() != 0 {
		t.Fatalf("expected no request, got %d", hits.Load())
	}
}
