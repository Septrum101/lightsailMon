package ddns

import "context"

// Provider keeps a DNS record pointing at an address.
type Provider interface {
	// Sync makes the name's record of the type (A or AAAA) resolve to ip.
	// It is a no-op when the record already does.
	Sync(ctx context.Context, recordType, name, ip string) error
}
