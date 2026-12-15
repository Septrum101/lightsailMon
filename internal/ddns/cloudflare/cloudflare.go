package cloudflare

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cloudflare/cloudflare-go"
)

// Cloudflare implements ddns.Provider for Cloudflare DNS.
type Cloudflare struct {
	client *cloudflare.API
}

// apiTimeout bounds each Cloudflare API request.
const apiTimeout = 10 * time.Second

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
// already has that content.
func (cf *Cloudflare) Sync(ctx context.Context, recordType, name, ip string) error {
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()

	if ip == "" {
		return errors.New("IP address is nil")
	}

	zoneID, records, err := cf.getRecords(ctx, recordType, name)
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
			return fmt.Errorf("create record failure, Error: %s", err)
		}
		return nil
	}

	for i := range records {
		if records[i].Content == ip {
			// The record already resolves to this address.
			return nil
		}

		_, err = cf.client.UpdateDNSRecord(ctx, cloudflare.ZoneIdentifier(zoneID), cloudflare.UpdateDNSRecordParams{
			Type:    recordType,
			ID:      records[i].ID,
			Content: ip,
		})
		if err != nil {
			return fmt.Errorf("update record failure, Error: %s", err)
		}
	}
	return nil
}

func (cf *Cloudflare) getRecords(ctx context.Context, recordType string, name string) (string, []cloudflare.DNSRecord, error) {
	zones, err := cf.client.ListZones(ctx)
	if err != nil {
		return "", nil, err
	}

	// Get zone
	zoneID := ""
	for i := range zones {
		if strings.Contains(name, zones[i].Name) {
			zoneID = zones[i].ID
		}
	}
	if zoneID == "" {
		return "", nil, errors.New("cannot find a valid zone")
	}

	records, _, err := cf.client.ListDNSRecords(ctx, cloudflare.ZoneIdentifier(zoneID), cloudflare.ListDNSRecordsParams{
		Type: recordType,
		Name: name,
	})
	if err != nil {
		return "", nil, err
	}
	return zoneID, records, nil
}
