// Package httpclient builds HTTP clients that retry a failed request with
// backoff.
package httpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Septrum101/lightsailMon/internal/backoff"
)

// Options tunes New.
type Options struct {
	// Timeout bounds each request.
	Timeout time.Duration
	// Retries is how often a failed request is tried again.
	Retries int
	// MinBackoff and MaxBackoff bound the wait before a retry.
	MinBackoff time.Duration
	MaxBackoff time.Duration
	// RetryOnStatus decides whether a response is tried again. Transport
	// errors always are; a nil RetryOnStatus makes every response final.
	RetryOnStatus func(status int) bool
	// RetryAfter returns the wait a response asks for. It replaces the wait
	// between MinBackoff and MaxBackoff, capped by MaxBackoff.
	RetryAfter func(resp *Response) time.Duration
	// Network pins every connection to a dial network such as tcp6. The
	// default leaves that to the resolver.
	Network string
	// Header is sent with every request: a credential that does not change.
	Header http.Header
	// Transport sends the requests; nil is the one of net/http.
	Transport http.RoundTripper
}

// Client sends requests, retrying the ones that fail.
type Client struct {
	http *http.Client
	opt  Options
}

// New returns a client that retries transport errors, and the statuses
// RetryOnStatus accepts, up to Retries times.
func New(opt Options) *Client {
	var tr http.RoundTripper
	switch {
	case opt.Transport != nil:
		tr = opt.Transport
	default:
		t := http.DefaultTransport.(*http.Transport).Clone()
		if opt.Network != "" {
			dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
			t.DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) {
				return dialer.DialContext(ctx, opt.Network, addr)
			}
			// A proxy would connect over an address family of its own.
			t.Proxy = nil
			t.ForceAttemptHTTP2 = true
		}
		tr = t
	}
	return &Client{
		http: &http.Client{Transport: tr, Timeout: opt.Timeout},
		opt:  opt,
	}
}

// Timeout is how long one request may take, the body included.
func (c *Client) Timeout() time.Duration { return c.http.Timeout }

// Response is the answer to a request, its body read into memory.
type Response struct {
	*http.Response
	body []byte
}

// Body is the answer as it was received.
func (r *Response) Body() []byte { return r.body }

// Text is the body as text.
func (r *Response) Text() string { return string(r.body) }

// JSON decodes the body into v when the answer is a success in JSON. Any
// other answer leaves v as it is, and the error says what the answer was.
func (r *Response) JSON(v any) error {
	if r.StatusCode < 200 || r.StatusCode > 299 {
		return fmt.Errorf("status %d", r.StatusCode)
	}
	if ct := r.Header.Get("Content-Type"); !strings.Contains(ct, "json") {
		return fmt.Errorf("content type %q", ct)
	}
	return json.Unmarshal(r.body, v)
}

// Get fetches rawURL.
func (c *Client) Get(ctx context.Context, rawURL string) (*Response, error) {
	return c.Do(ctx, http.MethodGet, rawURL, nil, "")
}

// PostJSON sends body to rawURL as JSON.
func (c *Client) PostJSON(ctx context.Context, rawURL string, body any) (*Response, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return c.Do(ctx, http.MethodPost, rawURL, data, "application/json")
}

// Do sends the request and returns what came of the last attempt. A request
// that fails on the way, or that is answered with a status RetryOnStatus
// accepts, is tried again, up to Retries times, after a wait between
// MinBackoff and MaxBackoff, or the one RetryAfter asks for. An answer that
// is still not accepted comes back without an error; a request that never got
// through does not come back at all.
func (c *Client) Do(ctx context.Context, method, rawURL string, body []byte, contentType string) (*Response, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	attempts := max(c.opt.Retries, 0) + 1
	for attempt := 1; ; attempt++ {
		resp, err := c.send(ctx, method, rawURL, body, contentType)
		if (err == nil && !c.retryStatus(resp)) || attempt == attempts {
			return resp, err
		}
		logAttempt(method, rawURL, attempt, attempts, resp, err)
		if !backoff.Sleep(ctx, c.wait(resp)) {
			return nil, ctx.Err()
		}
	}
}

// retryStatus reports whether the answer is one to try again for.
func (c *Client) retryStatus(resp *Response) bool {
	return c.opt.RetryOnStatus != nil && c.opt.RetryOnStatus(resp.StatusCode)
}

// send does one request and reads the whole answer.
func (c *Client) send(ctx context.Context, method, rawURL string, body []byte, contentType string) (*Response, error) {
	var content io.Reader
	if body != nil {
		content = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, content)
	if err != nil {
		return nil, err
	}
	for k, v := range c.opt.Header {
		req.Header[k] = append([]string(nil), v...)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		// The error names the URL it failed on, and a URL can carry a
		// secret: a Telegram bot token is in the path of its URL.
		return nil, withoutURL(err)
	}
	data, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return nil, err
	}
	return &Response{Response: resp, body: data}, nil
}

// wait is how long to wait before the next attempt: spread evenly between
// MinBackoff and MaxBackoff, or what RetryAfter makes of the answer.
func (c *Client) wait(resp *Response) time.Duration {
	if c.opt.RetryAfter != nil && resp != nil {
		if d := c.opt.RetryAfter(resp); d > 0 {
			return min(d, c.opt.MaxBackoff)
		}
	}
	span := max(c.opt.MaxBackoff-c.opt.MinBackoff, 0)
	if span == 0 {
		return max(c.opt.MinBackoff, 0)
	}
	return c.opt.MinBackoff + time.Duration(rand.Int64N(int64(span)))
}

// logAttempt notes a failed attempt in the debug log: the host only, for the
// path of a URL can carry a secret, as a Telegram bot token does.
func logAttempt(method, rawURL string, attempt, attempts int, resp *Response, err error) {
	host := rawURL
	if u, parseErr := url.Parse(rawURL); parseErr == nil {
		host = u.Host
	}
	if err == nil {
		err = fmt.Errorf("status %d", resp.StatusCode)
	}
	slog.Debug("http request failed",
		"method", method, "host", host,
		"attempt", attempt, "attempts", attempts,
		"err", withoutURL(err))
}

// ServerErrors retries the statuses a struggling or rate-limiting API
// answers with: 429 and everything from 500 on.
func ServerErrors(status int) bool {
	return status == http.StatusTooManyRequests || status >= 500
}

// AnyError retries every error status, 4xx included: for a connectivity
// check, anything but success means the way is broken.
func AnyError(status int) bool {
	return status > 299
}

// withoutURL returns err with the URL of a failed request cut down to its
// host, and left out when it does not even parse. net/http reports a failed
// request with its whole URL, and a URL can carry a secret: a Telegram bot
// token is in the path of its URL.
func withoutURL(err error) error {
	e, ok := errors.AsType[*url.Error](err)
	if !ok {
		return err
	}

	cut := *e
	if u, parseErr := url.Parse(e.URL); parseErr == nil {
		cut.URL = u.Host
	} else {
		cut.URL = ""
	}
	// What the URL error prints is part of what err prints; only that part
	// goes.
	return &urlCut{msg: strings.Replace(err.Error(), e.Error(), cut.Error(), 1), from: err}
}

// urlCut is an error that prints without the request URL. errors.Is and
// errors.As still see the error it was made from.
type urlCut struct {
	msg  string
	from error
}

func (e *urlCut) Error() string { return e.msg }

func (e *urlCut) Unwrap() error { return e.from }
