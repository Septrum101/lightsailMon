package google

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/go-resty/resty/v2"
	log "github.com/sirupsen/logrus"
)

// Google implements ddns.Provider for the Google Domains dynamic DNS API.
type Google struct {
	client *resty.Client

	mu   sync.Mutex
	last map[string]string // "A example.com" -> the last address pushed
}

// apiTimeout bounds each Google Domains API request.
const apiTimeout = 10 * time.Second

func New(c map[string]string) (*Google, error) {
	client := resty.New().
		SetBasicAuth(c["googledomain_username"], c["googledomain_password"]).
		SetBaseURL("https://domains.google.com").
		SetTimeout(apiTimeout)
	return &Google{client: client, last: map[string]string{}}, nil
}

// Sync pushes ip for the name. The API picks the A or AAAA record from the
// address itself; recordType only tells which last address to compare with,
// as an address already pushed for the name needs no request.
func (g *Google) Sync(ctx context.Context, recordType, name, ip string) error {
	if ip == "" {
		return errors.New("IP address is nil")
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
	resp, err := g.client.R().SetContext(ctx).SetQueryParams(map[string]string{
		"myip":     ip,
		"hostname": name,
	}).Get("/nic/update")
	if err != nil {
		return err
	}
	respStr := resp.String()
	if !strings.Contains(respStr, "good") && !strings.Contains(respStr, "nochg") {
		return fmt.Errorf("[%s] update record failure, Error: %s", name, respStr)
	}
	log.Printf("[%s] update record success, IP: %s", name, ip)
	return nil
}
