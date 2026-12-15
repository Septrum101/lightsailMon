package monitor

import (
	"context"

	"log/slog"

	"github.com/Septrum101/lightsailMon/internal/ipfamily"
	"github.com/Septrum101/lightsailMon/internal/node"
)

// staticIPClient allocates and releases the managed static IP of a region.
// *lightsail.Client is the one in use.
type staticIPClient interface {
	AllocateManagedStaticIP(ctx context.Context) error
	ReleaseManagedStaticIP(ctx context.Context) error
}

// renew rotates the addresses of the blocked nodes. The managed static IP is
// allocated once per client, a region with its credentials, that has a
// blocked IPv4 node, and released once every rotation is done.
func (s *Service) renew(blocked []*node.Node) {
	if len(blocked) == 0 {
		return
	}

	clients := map[staticIPClient]string{}
	for _, n := range blocked {
		if n.Family == ipfamily.IPv4 {
			clients[s.client[n]] = n.Instance().Region()
		}
	}
	for client, region := range clients {
		if err := client.AllocateManagedStaticIP(s.ctx); err != nil {
			slog.Error("static IP allocation failed", "region", region, "err", err)
		}
	}

	// One goroutine per instance renews its blocked nodes one after another.
	for _, group := range renewGroups(blocked) {
		if !s.acquire() {
			break
		}
		s.wg.Add(1)

		go func(nodes []*node.Node) {
			defer func() {
				s.wg.Done()
				<-s.worker
			}()

			for _, n := range nodes {
				n.Renew()
			}
		}(group)
	}
	s.wg.Wait()

	// release static IPs
	for client, region := range clients {
		if err := client.ReleaseManagedStaticIP(s.ctx); err != nil {
			slog.Error("static IP release failed", "region", region, "err", err)
		}
	}
}

// renewGroups splits blocked nodes by the instance they belong to, so that
// one instance's rotations never overlap. The groups keep the order in which
// the instances appear in nodes.
func renewGroups(nodes []*node.Node) [][]*node.Node {
	var groups [][]*node.Node
	index := map[string]int{}
	for _, n := range nodes {
		key := n.Instance().Region() + "/" + n.Instance().Name()
		if i, ok := index[key]; ok {
			groups[i] = append(groups[i], n)
			continue
		}
		index[key] = len(groups)
		groups = append(groups, []*node.Node{n})
	}
	return groups
}
