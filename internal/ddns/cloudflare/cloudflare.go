package cloudflare

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/cloudflare/cloudflare-go"
)

// Cloudflare implements ddns.Provider for Cloudflare DNS.
type Cloudflare struct {
	client *cloudflare.API

	mu sync.Mutex
	// zones are the account's zones as of the last lookup, and zonesAt
	// when that was. A lookup that finds no zone for a name lists them
	// again, so a zone added later is picked up.
	zones   []cloudflare.Zone
	zonesAt time.Time
}

const (
	// apiTimeout bounds each Cloudflare API request.
	apiTimeout = 10 * time.Second

	// zoneMaxAge is how long the zone list is reused before it is read
	// again.
	zoneMaxAge = time.Hour
)

// New returns a provider for the account the config belongs to.
func New(c map[string]string) (*Cloudflare, error) {
	client, err := cloudflare.New(c["cloudflare_api_key"], c["cloudflare_email"])
	if err != nil {
		return nil, err
	}
	return &Cloudflare{client: client}, nil
}

// Sync makes the name's record of the type resolve to ip. An existing record
// is updated and a missing one created; nothing is written when a record
// already has that content. Each outcome is logged: a write at info, a record
// that already resolves to the address at debug.
func (cf *Cloudflare) Sync(ctx context.Context, recordType, name, ip string) error {
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()

	if ip == "" {
		return errors.New("empty IP address")
	}

	zoneID, err := cf.zoneID(ctx, name)
	if err != nil {
		return err
	}

	records, _, err := cf.client.ListDNSRecords(ctx, cloudflare.ZoneIdentifier(zoneID), cloudflare.ListDNSRecordsParams{
		Type: recordType,
		Name: name,
	})
	if err != nil {
		return err
	}

	if len(records) == 0 {
		_, err := cf.client.CreateDNSRecord(ctx, cloudflare.ZoneIdentifier(zoneID), cloudflare.CreateDNSRecordParams{
			Type:    recordType,
			Name:    name,
			Content: ip,
		})
		if err != nil {
			return fmt.Errorf("create record: %w", err)
		}
		slog.Info("DNS record created", "domain", name, "ip", ip)
		return nil
	}

	for i := range records {
		if records[i].Content == ip {
			// The record already resolves to this address.
			slog.Debug("DNS record is up to date", "domain", name, "ip", ip)
			return nil
		}

		_, err = cf.client.UpdateDNSRecord(ctx, cloudflare.ZoneIdentifier(zoneID), cloudflare.UpdateDNSRecordParams{
			Type:    recordType,
			ID:      records[i].ID,
			Content: ip,
		})
		if err != nil {
			return fmt.Errorf("update record: %w", err)
		}
		slog.Info("DNS record updated", "domain", name, "from", records[i].Content, "ip", ip)
	}
	return nil
}

// zoneID returns the ID of the zone the name belongs to. Listing the zones
// is a request on its own, so they are kept from the last lookup.
func (cf *Cloudflare) zoneID(ctx context.Context, name string) (string, error) {
	cf.mu.Lock()
	zones, zonesAt := cf.zones, cf.zonesAt
	cf.mu.Unlock()

	if id, ok := matchZone(zones, name); ok && time.Since(zonesAt) < zoneMaxAge {
		return id, nil
	}

	zones, err := cf.client.ListZones(ctx)
	if err != nil {
		return "", err
	}

	cf.mu.Lock()
	cf.zones, cf.zonesAt = zones, time.Now()
	cf.mu.Unlock()

	id, ok := matchZone(zones, name)
	if !ok {
		return "", fmt.Errorf("no zone of the account covers %s", name)
	}
	return id, nil
}

// matchZone picks the zone the name belongs to: the longest one that is the
// name itself or a parent domain of it. Names are case-insensitive here.
func matchZone(zones []cloudflare.Zone, name string) (string, bool) {
	name = normalize(name)

	var (
		best     cloudflare.Zone
		bestName string
		found    bool
	)
	for _, zone := range zones {
		zoneName := normalize(zone.Name)
		if zoneName == "" || !inZone(name, zoneName) {
			continue
		}
		if !found || len(zoneName) > len(bestName) {
			best, bestName, found = zone, zoneName, true
		}
	}
	return best.ID, found
}

// inZone reports whether name is the zone itself or one of its subdomains.
func inZone(name, zone string) bool {
	return name == zone || strings.HasSuffix(name, "."+zone)
}

// normalize lowercases a DNS name and drops its trailing dot.
func normalize(name string) string {
	return strings.ToLower(strings.TrimSuffix(name, "."))
}
