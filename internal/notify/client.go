package notify

import (
	"time"

	"github.com/go-resty/resty/v2"

	"github.com/Septrum101/lightsailMon/internal/httpclient"
)

const (
	// requestTimeout bounds each request to a notification API, and a failed
	// one is retried after a wait from minBackoff up to maxBackoff.
	requestTimeout = 10 * time.Second
	retries        = 3
	minBackoff     = time.Second
	maxBackoff     = 10 * time.Second
)

// NewClient returns an HTTP client for a notification API. A request that
// fails on the way, or that is answered with 429 or a 5xx, is retried.
func NewClient() *resty.Client {
	return httpclient.New(httpclient.Options{
		Timeout:       requestTimeout,
		Retries:       retries,
		MinBackoff:    minBackoff,
		MaxBackoff:    maxBackoff,
		RetryOnStatus: httpclient.ServerErrors,
	})
}
