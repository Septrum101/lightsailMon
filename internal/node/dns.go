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

// recordType is the DNS record that holds the node's address.
func (n *Node) recordType() string {
	if n.Network == "tcp6" {
		return "AAAA"
	}
	return "A"
}

// updateDomain pushes the current node IP to the DDNS provider, retrying a
// failed sync with backoff.
func (n *Node) updateDomain() error {
	if n.DdnsClient == nil {
		return errors.New("ddns client is null")
	}

	return backoff.Retry(n.ctx, ddnsAttempts, ddnsBaseDelay, ddnsMaxDelay, func(_ int) error {
		return n.DdnsClient.Sync(n.ctx, n.recordType(), n.domain, n.ip)
	})
}

// SyncDNS makes the node's DNS record point at the current node IP. The
// provider skips the write when the record already does.
func (n *Node) SyncDNS() error {
	if n.DdnsClient == nil {
		return errors.New("ddns client is null")
	}
	if n.ip == "" {
		return errors.New("node has no valid IP resolved")
	}

	return n.DdnsClient.Sync(n.ctx, n.recordType(), n.domain, n.ip)
}
