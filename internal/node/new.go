package node

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/lightsail"
	"github.com/sirupsen/logrus"

	cfg "github.com/Septrum101/lightsailMon/internal/config"
)

// New builds one Node per configured network (tcp4/tcp6) for a config entry.
func New(ctx context.Context, configNode *cfg.Node, svc *lightsail.Client) []*Node {
	var nodes []*Node
	for _, network := range networks(configNode) {
		n := &Node{
			Timeout: time.Second * 5,
			Logger: logrus.WithFields(map[string]interface{}{
				"domain": fmt.Sprintf("%s(%s)", configNode.Domain, network),
			}),
			name:    configNode.InstanceName,
			region:  configNode.Region,
			Network: network,
			port:    configNode.Port,
			domain:  configNode.Domain,
			Svc:     svc,
			ctx:     ctx,
		}

		// resolve current instance IP
		if err := n.resolveIP(ipTypeOf(network)); err != nil {
			n.Logger.Errorf("failed to resolve instance IP: %v", err)
		}

		nodes = append(nodes, n)
	}

	return nodes
}

// networks returns the networks a config entry is monitored on. Network
// defaults to tcp4; the Ipv6 option adds tcp6, which renews the instance's
// IPv6 address, unless Network already lists it.
func networks(c *cfg.Node) []string {
	all := append([]string(nil), c.Network...)
	if len(all) == 0 {
		all = []string{"tcp4"}
	}
	if c.Ipv6 && !slices.Contains(all, "tcp6") {
		all = append(all, "tcp6")
	}
	return all
}
