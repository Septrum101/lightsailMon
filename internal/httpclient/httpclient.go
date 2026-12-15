// Package httpclient builds HTTP clients that retry a failed request with
// backoff.
package httpclient

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-resty/resty/v2"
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
	// Network pins every connection to a dial network such as tcp6. The
	// default leaves that to the resolver.
	Network string
}

// New returns a client that retries transport errors, and the statuses
// RetryOnStatus accepts, up to Retries times.
func New(opt Options) *resty.Client {
	client := resty.New().
		SetTimeout(opt.Timeout).
		SetRetryCount(opt.Retries).
		SetRetryWaitTime(opt.MinBackoff).
		SetRetryMaxWaitTime(opt.MaxBackoff).
		// A retry condition replaces resty's default of retrying transport
		// errors only, so those are retried here explicitly.
		AddRetryCondition(func(resp *resty.Response, err error) bool {
			return err != nil || (opt.RetryOnStatus != nil && opt.RetryOnStatus(resp.StatusCode()))
		}).
		AddRetryHook(func(resp *resty.Response, err error) {
			if resp == nil || resp.Request == nil {
				return
			}
			req := resp.Request
			if err == nil {
				err = fmt.Errorf("status %d", resp.StatusCode())
			}
			// The host only, and the error without its URL: a path can carry
			// a secret, as a Telegram bot token does.
			var host string
			if u, err := url.Parse(req.URL); err == nil {
				host = u.Host
			}
			slog.Debug("http request failed",
				"method", req.Method, "host", host,
				"attempt", req.Attempt, "attempts", opt.Retries+1,
				"err", WithoutURL(err))
		}).
		SetLogger(restyLogger{})

	if opt.Network != "" {
		dialer := &net.Dialer{}
		client.SetTransport(&http.Transport{
			DialContext: func(ctx context.Context, _ string, addr string) (net.Conn, error) {
				return dialer.DialContext(ctx, opt.Network, addr)
			},
		})
	}
	return client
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

// restyLogger takes the lines resty writes itself, one per failed attempt
// among them. Resty's own logger writes them straight to stderr, whatever
// the log level is, and with the whole request URL. They are detail, so they
// go to the debug log, the URL cut down to its host.
type restyLogger struct{}

func (restyLogger) Errorf(format string, v ...any) { restyLog(format, v...) }
func (restyLogger) Warnf(format string, v ...any)  { restyLog(format, v...) }
func (restyLogger) Debugf(format string, v ...any) { restyLog(format, v...) }

func restyLog(format string, v ...any) {
	for i, arg := range v {
		if err, ok := arg.(error); ok {
			v[i] = WithoutURL(err)
		}
	}
	slog.Default().Debug(fmt.Sprintf(format, v...))
}

// WithoutURL returns err with the URL of a failed request cut down to its
// host, and left out when it does not even parse. net/http reports a failed
// request with its whole URL, and a URL can carry a secret: a Telegram bot
// token is in the path of its URL.
func WithoutURL(err error) error {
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
