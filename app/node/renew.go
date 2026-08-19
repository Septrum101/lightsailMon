package node

import (
	"errors"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/lightsail"
	"github.com/aws/aws-sdk-go-v2/service/lightsail/types"
)

// resolveIP re-reads the instance and updates n.ip.
func (n *Node) resolveIP(ipType string) error {
	ctx, cancel := n.timeoutCtx()
	defer cancel()

	inst, err := n.Svc.GetInstance(ctx, &lightsail.GetInstanceInput{InstanceName: aws.String(n.name)})
	if err != nil {
		return fmt.Errorf("get instance: %w", err)
	}

	switch ipType {
	case "ipv4":
		n.ip = aws.ToString(inst.Instance.PublicIpAddress)
	case "ipv6":
		if len(inst.Instance.Ipv6Addresses) == 0 {
			return errors.New("instance has no ipv6 address assigned yet")
		}
		n.ip = aws.ToString(&inst.Instance.Ipv6Addresses[0])
	default:
		return fmt.Errorf("unsupported ip type: %s", ipType)
	}
	return nil
}

// setIp updates n.ip after an IP rotation; returns an error when the instance
// cannot be read or the requested address type is not available yet.
func (n *Node) setIp(ipType string) error {
	return n.resolveIP(ipType)
}

// ipTypeOf maps a network to the address type used with Lightsail.
func ipTypeOf(network string) string {
	if network == "tcp6" {
		return "ipv6"
	}
	return "ipv4"
}

// RefreshIP resolves the instance IP when the node has none yet (e.g. the
// boot-time GetInstance failed). It is a no-op once an IP is known and is
// meant to be called once per monitoring cycle.
func (n *Node) RefreshIP() error {
	if n.ip != "" {
		return nil
	}
	return n.resolveIP(ipTypeOf(n.Network))
}

// attachIP attaches the managed static IP to the instance.
func (n *Node) attachIP() {
	n.Logger.Debug("Attach static IP")
	ctx, cancel := n.timeoutCtx()
	defer cancel()
	if _, err := n.Svc.AttachStaticIp(ctx, &lightsail.AttachStaticIpInput{
		InstanceName: aws.String(n.name),
		StaticIpName: aws.String(ManagedStaticIpName),
	}); err != nil {
		n.Logger.Error(err)
	}
}

// detachIP detaches the managed static IP from the instance.
func (n *Node) detachIP() {
	n.Logger.Debug("Detach static IP")
	ctx, cancel := n.timeoutCtx()
	defer cancel()
	if _, err := n.Svc.DetachStaticIp(ctx, &lightsail.DetachStaticIpInput{
		StaticIpName: aws.String(ManagedStaticIpName),
	}); err != nil {
		n.Logger.Error(err)
	}
}

// disableDualStack switches the instance to IPv4-only.
func (n *Node) disableDualStack() {
	n.Logger.Debug("Disable dual-stack network")
	ctx, cancel := n.timeoutCtx()
	defer cancel()
	if _, err := n.Svc.SetIpAddressType(ctx, &lightsail.SetIpAddressTypeInput{
		IpAddressType: types.IpAddressTypeIpv4,
		ResourceName:  aws.String(n.name),
		ResourceType:  types.ResourceTypeInstance,
	}); err != nil {
		n.Logger.Error(err)
	}
}

// enableDualStack switches the instance back to dual-stack, triggering a new IPv6.
func (n *Node) enableDualStack() {
	n.Logger.Debug("Enable dual-stack network")
	ctx, cancel := n.timeoutCtx()
	defer cancel()
	if _, err := n.Svc.SetIpAddressType(ctx, &lightsail.SetIpAddressTypeInput{
		IpAddressType: types.IpAddressTypeDualstack,
		ResourceName:  aws.String(n.name),
		ResourceType:  types.ResourceTypeInstance,
	}); err != nil {
		n.Logger.Error(err)
	}
}

// RenewIP rotates the node's public IP (via static-IP re-attach for tcp4 or a
// dual-stack toggle for tcp6), re-checks connectivity, then syncs DNS and
// sends a notification.
func (n *Node) RenewIP() {
	n.Logger.Warn("Change node IP")
	isSuccess := false

outer:
	for i := 0; i < 3; i++ {
		switch n.Network {
		case "tcp4":
			n.attachIP()
			if !waitFor(n.ctx, time.Second*3) {
				break outer
			}
			n.detachIP()
			if err := n.setIp("ipv4"); err != nil {
				n.Logger.Error(err)
			}
		case "tcp6":
			n.disableDualStack()
			if !waitFor(n.ctx, time.Second*3) {
				break outer
			}
			n.enableDualStack()
			if err := n.setIp("ipv6"); err != nil {
				n.Logger.Error(err)
			}
		}

		// check again connection
		if _, err := n.checkConnection(); err != nil {
			n.Logger.Errorf("Renew IP post check: %v attempt retry.. (%d/3)", err, i+1)
		} else {
			n.Logger.Info("Renew IP post check: success")
			isSuccess = true
			break outer
		}
	}

	if err := n.updateDomain(); err != nil {
		n.Logger.Info(err)
	}

	if err := n.pushMessage(isSuccess); err != nil {
		n.Logger.Error(err)
	}
}
