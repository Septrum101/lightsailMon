package httpclient

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-resty/resty/v2"
)

// fastClient is New with waits short enough for tests.
func fastClient(retries int, retryOnStatus func(int) bool) *resty.Client {
	return New(Options{Timeout: 5 * time.Second, Retries: retries, MinBackoff: time.Millisecond, MaxBackoff: 2 * time.Millisecond,
		RetryOnStatus: retryOnStatus})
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

func TestRetriesUntilSuccess(t *testing.T) {
	const retries = 2
	srv, hits := countingServer(t, http.StatusInternalServerError, http.StatusTooManyRequests, http.StatusOK)

	resp, err := fastClient(retries, ServerErrors).R().Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode() != http.StatusOK {
		t.Fatalf("status = %d, want %d", resp.StatusCode(), http.StatusOK)
	}
	if want := int32(retries + 1); hits.Load() != want {
		t.Fatalf("expected %d requests, got %d", want, hits.Load())
	}
}

func TestGivesUpAfterTheRetries(t *testing.T) {
	const retries = 2
	srv, hits := countingServer(t, http.StatusInternalServerError)

	resp, err := fastClient(retries, ServerErrors).R().Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode() != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", resp.StatusCode(), http.StatusInternalServerError)
	}
	if want := int32(retries + 1); hits.Load() != want {
		t.Fatalf("expected %d requests, got %d", want, hits.Load())
	}
}

func TestServerErrorsLeavesClientErrorsAlone(t *testing.T) {
	srv, hits := countingServer(t, http.StatusForbidden)

	resp, err := fastClient(3, ServerErrors).R().Get(srv.URL)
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

// TestAnyErrorRetriesEveryFailure covers the connectivity check, for which a
// 403 from the captive portal is as much a failure as a 500.
func TestAnyErrorRetriesEveryFailure(t *testing.T) {
	const retries = 2
	srv, hits := countingServer(t, http.StatusInternalServerError, http.StatusForbidden, http.StatusOK)

	resp, err := fastClient(retries, AnyError).R().Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode() != http.StatusOK {
		t.Fatalf("status = %d, want %d", resp.StatusCode(), http.StatusOK)
	}
	if want := int32(retries + 1); hits.Load() != want {
		t.Fatalf("expected %d requests, got %d", want, hits.Load())
	}
}

func TestRetriesTransportErrors(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			conn.Close()
		}
	}))
	defer srv.Close()

	const retries = 3
	if _, err := fastClient(retries, ServerErrors).R().Get(srv.URL); err == nil {
		t.Fatal("expected an error once the retries ran out")
	}
	if want := int32(retries + 1); hits.Load() != want {
		t.Fatalf("expected %d requests, got %d", want, hits.Load())
	}
}

// TestNoStatusPolicyMakesResponsesFinal covers a nil RetryOnStatus: only the
// way to the server is retried, never what it answers.
func TestNoStatusPolicyMakesResponsesFinal(t *testing.T) {
	srv, hits := countingServer(t, http.StatusServiceUnavailable)

	if _, err := fastClient(3, nil).R().Get(srv.URL); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected the 503 to be final, got %d requests", hits.Load())
	}
}
