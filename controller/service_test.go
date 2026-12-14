package controller

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-resty/resty/v2"
)

// fastGateClient is newConnectivityClient with waits short enough for tests.
func fastGateClient() *resty.Client {
	return newConnectivityClient("tcp4", 5).
		SetRetryWaitTime(time.Millisecond).
		SetRetryMaxWaitTime(2 * time.Millisecond)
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

func TestConnectivityClientRetriesFailures(t *testing.T) {
	srv, hits := countingServer(t, http.StatusInternalServerError, http.StatusForbidden, http.StatusOK)

	resp, err := fastGateClient().R().Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode() != http.StatusOK {
		t.Fatalf("status = %d, want %d", resp.StatusCode(), http.StatusOK)
	}
	// The gate counts anything above 299 as a failure, 403 included.
	if want := int32(gateRetries + 1); hits.Load() != want {
		t.Fatalf("expected %d requests, got %d", want, hits.Load())
	}
}

func TestConnectivityClientGivesUpAfterRetries(t *testing.T) {
	srv, hits := countingServer(t, http.StatusInternalServerError)

	resp, err := fastGateClient().R().Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode() != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", resp.StatusCode(), http.StatusInternalServerError)
	}
	if want := int32(gateRetries + 1); hits.Load() != want {
		t.Fatalf("expected %d requests, got %d", want, hits.Load())
	}
}
