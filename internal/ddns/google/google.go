package google

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Septrum101/lightsailMon/internal/httpclient"
)

// Google implements ddns.Provider for the Google Domains dynamic DNS API.
type Google struct {
	client *httpclient.Client
	// api is the update endpoint, over the provider's base URL.
	api string

	mu   sync.Mutex
	last map[string]string // "A example.com" -> the last address pushed
}

// apiTimeout bounds each Google Domains API request.
const apiTimeout = 10 * time.Second

// apiURL is the update endpoint of the Google Domains API.
const apiURL = "https://domains.google.com/nic/update"

// New returns a provider for the account the config belongs to.
func New(c map[string]string) (*Google, error) {
	// The API takes the account by HTTP basic authentication.
	auth := base64.StdEncoding.EncodeToString(
		[]byte(c["googledomain_username"] + ":" + c["googledomain_password"]))
	client := httpclient.New(httpclient.Options{
		Timeout: apiTimeout,
		Header:  http.Header{"Authorization": {"Basic " + auth}},
	})
	return &Google{client: client, api: apiURL, last: map[string]string{}}, nil
}

// Sync pushes ip for the name. The API picks the A or AAAA record from the
// address itself; recordType only tells which last address to compare with,
// as an address already pushed for the name needs no request.
func (g *Google) Sync(ctx context.Context, recordType, name, ip string) error {
	if ip == "" {
		return errors.New("empty IP address")
	}

	key := recordType + " " + name
	g.mu.Lock()
	unchanged := g.last[key] == ip
	g.mu.Unlock()
	if unchanged {
		// The record already resolves to this address.
		return nil
	}

	if err := g.push(ctx, ip, name); err != nil {
		return err
	}

	g.mu.Lock()
	g.last[key] = ip
	g.mu.Unlock()
	return nil
}

func (g *Google) push(ctx context.Context, ip, name string) error {
	query := url.Values{"myip": {ip}, "hostname": {name}}
	resp, err := g.client.Get(ctx, g.api+"?"+query.Encode())
	if err != nil {
		return err
	}
	respStr := resp.Text()
	if !strings.Contains(respStr, "good") && !strings.Contains(respStr, "nochg") {
		return fmt.Errorf("update record: %s", respStr)
	}
	slog.Info("DNS record is up to date", "domain", name, "ip", ip)
	return nil
}
