package httpclient

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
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

func TestWithoutURL(t *testing.T) {
	cause := errors.New("i/o timeout")
	const api = "https://api.example.org/bot123:secret/sendMessage"
	err := WithoutURL(fmt.Errorf("send: %w", &url.Error{Op: "Post", URL: api, Err: cause}))

	if want := `send: Post "api.example.org": i/o timeout`; err.Error() != want {
		t.Errorf("got %q, want %q", err, want)
	}
	if !errors.Is(err, cause) {
		t.Error("the cause is lost")
	}

	// A URL that does not parse, as with a misspelled host, is left out.
	err = WithoutURL(&url.Error{Op: "parse", URL: "https://api example.org/bot123:secret/sendMessage", Err: errors.New("bad host")})
	if strings.Contains(err.Error(), "secret") {
		t.Errorf("the token is in %q", err)
	}

	// An error without a URL is returned as it is.
	plain := errors.New("plain")
	if WithoutURL(plain) != plain {
		t.Error("an error without a URL was changed")
	}
}

// captureLogs sends the debug log, this package's lines and resty's, to the
// buffer it returns.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()

	var out bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &out
}

// assertNoToken fails when the token shows in text.
func assertNoToken(t *testing.T, text string) {
	t.Helper()

	if strings.Contains(text, "123:secret") {
		t.Fatalf("the token shows:\n%s", text)
	}
}

// TestFailedRequestsLeaveTheURLOut covers the line a failed attempt gets
// from the retry hook: a URL can carry a secret, as a Telegram bot token
// does.
func TestFailedRequestsLeaveTheURLOut(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			conn.Close()
		}
	}))
	defer srv.Close()
	out := captureLogs(t)

	if _, err := fastClient(1, ServerErrors).R().Get(srv.URL + "/bot123:secret/sendMessage"); err == nil {
		t.Fatal("expected the request to fail")
	}

	logged := out.String()
	assertNoToken(t, logged)
	for _, want := range []string{"http request failed", strings.TrimPrefix(srv.URL, "http://")} {
		if !strings.Contains(logged, want) {
			t.Errorf("the log has no %q:\n%s", want, logged)
		}
	}
}

// TestRestysOwnLinesLeaveTheURLOut covers the lines resty writes itself,
// which carry the URL of the failed request.
func TestRestysOwnLinesLeaveTheURLOut(t *testing.T) {
	out := captureLogs(t)

	err := &url.Error{Op: "Post", URL: "https://api.example.org/bot123:secret/sendMessage", Err: errors.New("EOF")}
	restyLogger{}.Warnf("%v, Attempt %v", err, 1)
	restyLogger{}.Errorf("%v", err)
	restyLogger{}.Warnf("Using Basic Auth in HTTP mode is not secure, use HTTPS")

	logged := out.String()
	assertNoToken(t, logged)
	// TextHandler escapes the quotes, so the host and the attempt are looked
	// for apart.
	for _, want := range []string{"api.example.org", "EOF, Attempt 1", "Basic Auth"} {
		if !strings.Contains(logged, want) {
			t.Errorf("the log has no %q:\n%s", want, logged)
		}
	}
}
