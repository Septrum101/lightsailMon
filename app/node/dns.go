package node

import (
	"errors"
	"time"
)

// updateDomain pushes the current node IP to the DDNS provider.
func (n *Node) updateDomain() error {
	if n.DdnsClient == nil {
		return errors.New("ddns client is null")
	}

	var err error
	for i := 0; i < 3; i++ {
		if err = n.DdnsClient.AddUpdateDomainRecords(n.Network, n.domain, n.ip); err != nil {
			time.Sleep(time.Second * 5)
			continue
		}

		return nil
	}

	return err
}

// UpdateDomainIp checks DNS for a drift and fixes it when the record no longer
// points at the current node IP.
func (n *Node) UpdateDomainIp() error {
	if n.DdnsClient == nil {
		return errors.New("ddns client is null")
	}
	if n.ip == "" {
		return errors.New("node has no valid IP resolved")
	}

	// check domain sync with ip
	var (
		domainIps map[string]bool
		err       error
	)

	switch n.Network {
	case "tcp4":
		domainIps, err = n.DdnsClient.GetDomainRecords("A", n.domain)
	case "tcp6":
		domainIps, err = n.DdnsClient.GetDomainRecords("AAAA", n.domain)
	}
	if err != nil {
		return err
	}

	if _, ok := domainIps[n.ip]; !ok {
		if err := n.DdnsClient.AddUpdateDomainRecords(n.Network, n.domain, n.ip); err != nil {
			return err
		}
	}

	return nil
}
