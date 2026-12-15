package monitor

import (
	"github.com/Septrum101/lightsailMon/internal/ipfamily"
	"github.com/Septrum101/lightsailMon/internal/node"
)

// blockedNodes probes every node and returns those that are unreachable.
// Each node's DNS record is synced along the way, blocked or not.
func (s *Service) blockedNodes(hasIPv6 bool) []*node.Node {
	nodesChan := make(chan *node.Node)

	// Probe the nodes concurrently, as far as the worker pool allows.
	for i := range s.nodes {
		if !s.acquire() {
			break
		}
		s.wg.Add(1)

		go func(n *node.Node) {
			defer func() {
				<-s.worker
				s.wg.Done()
			}()

			// Nothing can be said about a tcp6 node from a host without IPv6;
			// the cycle said so once for all of them.
			if n.Family == ipfamily.IPv6 && !hasIPv6 {
				return
			}

			// self-heal: a node whose boot-time resolution failed is retried
			// each cycle so it can be probed and synced without a restart.
			if err := n.Resolve(); err != nil {
				// Logged here and nowhere else: without an address there is
				// nothing to sync or to probe.
				n.Logger.Warn("could not resolve the address, retrying next cycle", "err", err)
				return
			}

			// Sync the DNS record alongside the probe; counted before launch so
			// the cycle never leaves an untracked goroutine behind.
			s.wg.Add(1)
			go func() {
				defer s.wg.Done()
				if err := n.SyncDNS(); err != nil {
					n.Logger.Error("DNS sync failed", "err", err)
				}
			}()

			if n.IsBlocked() {
				nodesChan <- n
			}
		}(s.nodes[i])
	}

	// Close the channel once every node is done.
	go func() {
		s.wg.Wait()
		close(nodesChan)
	}()

	var blocked []*node.Node
	for n := range nodesChan {
		blocked = append(blocked, n)
	}

	return blocked
}
