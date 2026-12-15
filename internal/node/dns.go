package node

import (
	"errors"
	"time"

	"github.com/Septrum101/lightsailMon/internal/backoff"
)

const (
	// ddnsAttempts and the delays retry a DDNS sync that failed.
	ddnsAttempts  = 3
	ddnsBaseDelay = 2 * time.Second
	ddnsMaxDelay  = 4 * time.Second
)

// SyncDNS makes the node's DNS record point at its address, retrying a
// failed sync with backoff. The provider skips the write when the record
// already matches. It is a no-op without a provider.
func (n *Node) SyncDNS() error {
	if n.ddns == nil {
		return nil
	}

	ip := n.Address()
	if ip == "" {
		return errors.New("node has no valid IP resolved")
	}

	return backoff.Retry(n.ctx, ddnsAttempts, ddnsBaseDelay, ddnsMaxDelay, func(_ int) error {
		return n.ddns.Sync(n.ctx, n.Family.RecordType(), n.domain, ip)
	})
}
