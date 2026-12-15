// Package httpclient builds HTTP clients that retry a failed request with
// backoff.
package httpclient

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/go-resty/resty/v2"
	log "github.com/sirupsen/logrus"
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
			if err == nil {
				err = fmt.Errorf("status %d", resp.StatusCode())
			}
			log.Debugf("[http] %s %s: attempt %d failed: %v", resp.Request.Method, resp.Request.URL, resp.Request.Attempt, err)
		})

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
