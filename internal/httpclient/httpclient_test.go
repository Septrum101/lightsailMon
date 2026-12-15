package httpclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var ctx = context.Background()

// fastClient is New with waits short enough for tests.
func fastClient(retries int, retryOnStatus func(int) bool) *Client {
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

	resp, err := fastClient(retries, ServerErrors).Get(ctx, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
	if want := int32(retries + 1); hits.Load() != want {
		t.Fatalf("expected %d requests, got %d", want, hits.Load())
	}
}

func TestGivesUpAfterTheRetries(t *testing.T) {
	const retries = 2
	srv, hits := countingServer(t, http.StatusInternalServerError)

	resp, err := fastClient(retries, ServerErrors).Get(ctx, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusInternalServerError)
	}
	if want := int32(retries + 1); hits.Load() != want {
		t.Fatalf("expected %d requests, got %d", want, hits.Load())
	}
}

func TestServerErrorsLeavesClientErrorsAlone(t *testing.T) {
	srv, hits := countingServer(t, http.StatusForbidden)

	resp, err := fastClient(3, ServerErrors).Get(ctx, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusForbidden)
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

	resp, err := fastClient(retries, AnyError).Get(ctx, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusOK)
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
	if _, err := fastClient(retries, ServerErrors).Get(ctx, srv.URL); err == nil {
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

	if _, err := fastClient(3, nil).Get(ctx, srv.URL); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected the 503 to be final, got %d requests", hits.Load())
	}
}

// TestPostJSONResendsTheBody covers a retried POST: the body has to go with
// every attempt, and as JSON.
func TestPostJSONResendsTheBody(t *testing.T) {
	var (
		mu     sync.Mutex
		bodies []string
		types  []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies, types = append(bodies, string(body)), append(types, r.Header.Get("Content-Type"))
		n := len(bodies)
		mu.Unlock()
		if n < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()

	resp, err := fastClient(2, ServerErrors).PostJSON(ctx, srv.URL, map[string]string{"token": "t"})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if resp.StatusCode != http.StatusOK || len(bodies) != 3 {
		t.Fatalf("status %d after %d requests", resp.StatusCode, len(bodies))
	}
	for i := range bodies {
		if bodies[i] != `{"token":"t"}` || types[i] != "application/json" {
			t.Errorf("request %d: body %q, content type %q", i+1, bodies[i], types[i])
		}
	}
}

// TestRetryAfterReplacesTheWait covers the wait a response asks for, as
// Telegram's 429 does: it replaces the backoff, capped by MaxBackoff.
func TestRetryAfterReplacesTheWait(t *testing.T) {
	srv, _ := countingServer(t, http.StatusServiceUnavailable, http.StatusOK)
	asked := 0
	client := New(Options{Timeout: 5 * time.Second, Retries: 1, MinBackoff: time.Millisecond, MaxBackoff: 300 * time.Millisecond,
		RetryOnStatus: ServerErrors,
		RetryAfter: func(_ *Response) time.Duration {
			asked++
			return time.Hour
		}})

	start := time.Now()
	if _, err := client.Get(ctx, srv.URL); err != nil {
		t.Fatal(err)
	}
	if waited := time.Since(start); waited < 150*time.Millisecond || waited > 5*time.Second {
		t.Fatalf("waited %v, want the hour capped at MaxBackoff", waited)
	}
	if asked != 1 {
		t.Fatalf("RetryAfter was called %d times, want once, after the failed attempt", asked)
	}
}

func TestJSONDecodesOnlyASuccessInJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":200}`))
		case "/text":
			_, _ = w.Write([]byte(`{"code":200}`))
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"code":500}`))
		}
	}))
	defer srv.Close()

	var v struct {
		Code int `json:"code"`
	}
	resp, err := fastClient(0, nil).Get(ctx, srv.URL+"/ok")
	if err != nil {
		t.Fatal(err)
	}
	if err := resp.JSON(&v); err != nil || v.Code != 200 {
		t.Fatalf("a 2xx in JSON: %v, code %d", err, v.Code)
	}

	v.Code = 0
	resp, _ = fastClient(0, nil).Get(ctx, srv.URL+"/text")
	if err := resp.JSON(&v); err == nil || v.Code != 0 {
		t.Fatalf("a 2xx not in JSON: %v, code %d; want an error and v untouched", err, v.Code)
	}

	resp, _ = fastClient(0, nil).Get(ctx, srv.URL+"/fail")
	if err := resp.JSON(&v); err == nil || v.Code != 0 {
		t.Fatalf("a 5xx in JSON: %v, code %d; want an error and v untouched", err, v.Code)
	}
}

func TestTimeoutBoundsARequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()

	start := time.Now()
	_, err := New(Options{Timeout: 50 * time.Millisecond}).Get(ctx, srv.URL)
	var urlErr *url.Error
	if !errors.As(err, &urlErr) || !urlErr.Timeout() {
		t.Fatalf("want a timeout, got %v", err)
	}
	if waited := time.Since(start); waited > 2*time.Second {
		t.Fatalf("the request took %v, the timeout does not bound it", waited)
	}
}

// TestHeaderGoesWithEveryRequest covers a credential set once for a client.
func TestHeaderGoesWithEveryRequest(t *testing.T) {
	var mu sync.Mutex
	var auth []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auth = append(auth, r.Header.Get("Authorization"))
		n := len(auth)
		mu.Unlock()
		if n == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()
	client := New(Options{Timeout: 5 * time.Second, Retries: 1, MinBackoff: time.Millisecond, MaxBackoff: 2 * time.Millisecond,
		RetryOnStatus: ServerErrors,
		Header:        http.Header{"Authorization": {"Basic dTpw"}},
	})

	if _, err := client.Get(ctx, srv.URL); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(auth) != 2 {
		t.Fatalf("%d requests, want the one that failed and its retry", len(auth))
	}
	for i, a := range auth {
		if a != "Basic dTpw" {
			t.Errorf("request %d: Authorization %q", i+1, a)
		}
	}
}

func TestWithoutURL(t *testing.T) {
	cause := errors.New("i/o timeout")
	const api = "https://api.example.org/bot123:secret/sendMessage"
	err := withoutURL(fmt.Errorf("send: %w", &url.Error{Op: "Post", URL: api, Err: cause}))

	if want := `send: Post "api.example.org": i/o timeout`; err.Error() != want {
		t.Errorf("got %q, want %q", err, want)
	}
	if !errors.Is(err, cause) {
		t.Error("the cause is lost")
	}

	// A URL that does not parse, as with a misspelled host, is left out.
	err = withoutURL(&url.Error{Op: "parse", URL: "https://api example.org/bot123:secret/sendMessage", Err: errors.New("bad host")})
	if strings.Contains(err.Error(), "secret") {
		t.Errorf("the token is in %q", err)
	}

	// An error without a URL is returned as it is.
	plain := errors.New("plain")
	if withoutURL(plain) != plain {
		t.Error("an error without a URL was changed")
	}
}

// captureLogs sends the debug log, this package's lines among them, to the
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

// TestFailedRequestsLeaveTheURLOut covers the line a failed attempt gets:
// a URL can carry a secret, as a Telegram bot token does.
func TestFailedRequestsLeaveTheURLOut(t *testing.T) {
	srv, _ := dropServer(t)
	out := captureLogs(t)

	if _, err := fastClient(1, ServerErrors).Get(ctx, srv.URL+"/bot123:secret/sendMessage"); err == nil {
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

// TestAFailedRequestLeavesTheURLOut covers the error a failed request comes
// back with, which net/http reports with the whole URL.
func TestAFailedRequestLeavesTheURLOut(t *testing.T) {
	srv, _ := dropServer(t)

	_, err := fastClient(0, nil).Get(ctx, srv.URL+"/bot123:secret/sendMessage")
	if err == nil {
		t.Fatal("expected the request to fail")
	}
	assertNoToken(t, err.Error())
	if !strings.Contains(err.Error(), strings.TrimPrefix(srv.URL, "http://")) {
		t.Errorf("the error does not name the host: %v", err)
	}
}

// dropServer closes the connection on every request.
func dropServer(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			conn.Close()
		}
	}))
	t.Cleanup(srv.Close)

	return srv, &hits
}
