package telegram

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Septrum101/lightsailMon/internal/httpclient"
	"github.com/Septrum101/lightsailMon/internal/notify"
)

// maxWait bounds the retry delays in tests; it also caps the retry_after.
const maxWait = 300 * time.Millisecond

// useTestServer routes the package client through srv, with short default waits.
func useTestServer(t *testing.T, srv *httptest.Server) *Telegram {
	t.Helper()

	previous := cli
	t.Cleanup(func() { cli = previous })
	cli = notify.NewClient(func(o httpclient.Options) httpclient.Options {
		o.Transport = srv.Client().Transport
		o.RetryAfter = retryAfter
		o.MinBackoff = time.Millisecond
		o.MaxBackoff = maxWait
		return o
	})

	return &Telegram{APIHost: strings.TrimPrefix(srv.URL, "https://"), ChatID: "1", Token: "token"}
}

func TestSendSucceeds(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
	}))
	defer srv.Close()
	tg := useTestServer(t, srv)

	if err := tg.Send(context.Background(), "node(test)", "IP changed: 203.0.113.7"); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 request, got %d", hits.Load())
	}
}

func TestSendReturnsErrorOnClientError(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`))
	}))
	defer srv.Close()
	tg := useTestServer(t, srv)

	err := tg.Send(context.Background(), "node(test)", "IP changed: 203.0.113.7")
	if err == nil || !strings.Contains(err.Error(), "Forbidden") {
		t.Fatalf("expected the Telegram error to surface, got %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("a 4xx response must not be retried, got %d requests", hits.Load())
	}
}

// TestSendErrorLeavesTheTokenOut covers a send that fails on the way:
// net/http reports it with the whole URL, and the URL carries the bot token.
func TestSendErrorLeavesTheTokenOut(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			conn.Close()
		}
	}))
	defer srv.Close()
	tg := useTestServer(t, srv)

	err := tg.Send(context.Background(), "node(test)", "IP changed: 203.0.113.7")
	if err == nil {
		t.Fatal("expected the send to fail")
	}
	if strings.Contains(err.Error(), tg.Token) {
		t.Fatalf("the error carries the token: %v", err)
	}
	if !strings.Contains(err.Error(), tg.APIHost) {
		t.Errorf("the error does not name the API host: %v", err)
	}
}

func TestSendHonoursRetryAfter(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if hits.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"ok":false,"error_code":429,"description":"Too Many Requests: retry after 1","parameters":{"retry_after":1}}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
	}))
	defer srv.Close()
	tg := useTestServer(t, srv)

	start := time.Now()
	if err := tg.Send(context.Background(), "node(test)", "IP changed: 203.0.113.7"); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 2 {
		t.Fatalf("expected a retry after the 429, got %d requests", hits.Load())
	}
	// retry_after (1s) is capped at maxWait; the default backoff is a fraction
	// of a millisecond here.
	if waited := time.Since(start); waited < maxWait/2 {
		t.Fatalf("retried after %v, retry_after was not honoured", waited)
	}
}
