package notify

import (
	"fmt"
	"net/http"
	"time"

	"github.com/go-resty/resty/v2"
	log "github.com/sirupsen/logrus"
)

const (
	notifyTimeout = 10 * time.Second

	// notifyRetries is how often a failed request is retried, waiting from
	// notifyMinBackoff up to notifyMaxBackoff in between.
	notifyRetries    = 3
	notifyMinBackoff = time.Second
	notifyMaxBackoff = 10 * time.Second
)

// NewClient returns an HTTP client for a notification API. Transport errors,
// rate limiting (429) and server errors (5xx) are retried with backoff; any
// other response is final.
func NewClient() *resty.Client {
	return resty.New().
		SetTimeout(notifyTimeout).
		SetRetryCount(notifyRetries).
		SetRetryWaitTime(notifyMinBackoff).
		SetRetryMaxWaitTime(notifyMaxBackoff).
		// A retry condition replaces resty's default of retrying transport
		// errors, so those are retried here explicitly.
		AddRetryCondition(func(resp *resty.Response, err error) bool {
			if err != nil {
				return true
			}
			return resp.StatusCode() == http.StatusTooManyRequests || resp.StatusCode() >= 500
		}).
		AddRetryHook(func(resp *resty.Response, err error) {
			if resp == nil || resp.Request == nil {
				return
			}
			if err == nil {
				err = fmt.Errorf("status %d", resp.StatusCode())
			}
			log.Debugf("[notify] %s %s: attempt %d failed: %v", resp.Request.Method, resp.Request.URL, resp.Request.Attempt, err)
		})
}
