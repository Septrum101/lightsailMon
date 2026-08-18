package node

import (
	"context"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/lightsail"
	"github.com/sirupsen/logrus"

	cfg "github.com/Septrum101/lightsailMon/config"
)

// New builds one Node per configured network (tcp4/tcp6) for a config entry.
func New(ctx context.Context, configNode *cfg.Node, svc *lightsail.Client) []*Node {
	var nodes []*Node
	for i := range configNode.Network {
		network := configNode.Network[i]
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
		ipType := "ipv4"
		if network == "tcp6" {
			ipType = "ipv6"
		}
		if err := n.resolveIP(ipType); err != nil {
			n.Logger.Errorf("failed to resolve instance IP: %v", err)
		}

		nodes = append(nodes, n)
	}

	return nodes
}
