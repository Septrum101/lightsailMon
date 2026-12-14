package notify

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-resty/resty/v2"
)

// fastClient is NewClient with waits short enough for tests.
func fastClient() *resty.Client {
	return NewClient().SetRetryWaitTime(time.Millisecond).SetRetryMaxWaitTime(2 * time.Millisecond)
}

// countingServer answers with the given statuses in order, repeating the last
// one, and counts the requests.
func countingServer(t *testing.T, statuses ...int) (*httptest.Server, *atomic.Int32) {
	t.Helper()

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := int(hits.Add(1)) - 1
		if n >= len(statuses) {
			n = len(statuses) - 1
		}
		w.WriteHeader(statuses[n])
	}))
	t.Cleanup(srv.Close)

	return srv, &hits
}

func TestClientRetriesUntilSuccess(t *testing.T) {
	srv, hits := countingServer(t, http.StatusInternalServerError, http.StatusTooManyRequests, http.StatusOK)

	resp, err := fastClient().R().Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode() != http.StatusOK {
		t.Fatalf("status = %d, want %d", resp.StatusCode(), http.StatusOK)
	}
	if hits.Load() != 3 {
		t.Fatalf("expected 3 requests, got %d", hits.Load())
	}
}

func TestClientDoesNotRetryClientErrors(t *testing.T) {
	srv, hits := countingServer(t, http.StatusForbidden)

	resp, err := fastClient().R().Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode() != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", resp.StatusCode(), http.StatusForbidden)
	}
	if hits.Load() != 1 {
		t.Fatalf("4xx responses other than 429 must not be retried, got %d requests", hits.Load())
	}
}

func TestClientRetriesTransportErrors(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			conn.Close()
		}
	}))
	defer srv.Close()

	if _, err := fastClient().R().Get(srv.URL); err == nil {
		t.Fatal("expected an error once the retries ran out")
	}
	if want := int32(notifyRetries + 1); hits.Load() != want {
		t.Fatalf("expected %d requests, got %d", want, hits.Load())
	}
}
