package node

import (
	"errors"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/lightsail"
	"github.com/aws/aws-sdk-go-v2/service/lightsail/types"

	"github.com/Septrum101/lightsailMon/internal/backoff"
)

const (
	// readyAttempts and the delays poll the instance after an IP rotation
	// until the new address is assigned, for about 30s at most.
	readyAttempts  = 8
	readyBaseDelay = 2 * time.Second
	readyMaxDelay  = 5 * time.Second
)

// getInstance fetches the Lightsail instance with the node's timeout context.
func (n *Node) getInstance() (*lightsail.GetInstanceOutput, error) {
	ctx, cancel := n.timeoutCtx()
	defer cancel()
	return n.Svc.GetInstance(ctx, &lightsail.GetInstanceInput{InstanceName: aws.String(n.name)})
}

// resolveIP re-reads the instance and updates n.ip.
func (n *Node) resolveIP(ipType string) error {
	switch ipType {
	case "ipv4":
		return n.readIp(ipType)
	case "ipv6":
		return n.resolveIPv6()
	default:
		return fmt.Errorf("unsupported ip type: %s", ipType)
	}
}

// resolveIPv6 makes sure the instance is dual-stack and updates n.ip with its
// IPv6 address. A single-IPv4 instance is switched to dual-stack first so an
// IPv6 can be provisioned.
func (n *Node) resolveIPv6() error {
	inst, err := n.getInstance()
	if err != nil {
		return fmt.Errorf("get instance: %w", err)
	}

	if inst.Instance.IpAddressType != types.IpAddressTypeDualstack {
		if err := n.enableDualStack(); err != nil {
			return fmt.Errorf("enable dual-stack: %w", err)
		}
		if !waitFor(n.ctx, time.Second*3) {
			return n.ctx.Err()
		}
		inst, err = n.getInstance()
		if err != nil {
			return fmt.Errorf("get instance: %w", err)
		}
		if inst.Instance.IpAddressType != types.IpAddressTypeDualstack {
			return errors.New("instance is still single-IPv4 after enabling dual-stack")
		}
	}

	return n.takeIp(inst, "ipv6")
}

// takeIp updates n.ip with the instance address of the given type. It returns
// an error, leaving n.ip untouched, when that address is not assigned yet.
func (n *Node) takeIp(inst *lightsail.GetInstanceOutput, ipType string) error {
	switch ipType {
	case "ipv4":
		ip := aws.ToString(inst.Instance.PublicIpAddress)
		if ip == "" {
			return errors.New("instance has no public ipv4 address assigned yet")
		}
		n.ip = ip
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

// readIp re-reads the instance and updates n.ip; returns an error when the
// instance cannot be read or the requested address type is not assigned yet.
func (n *Node) readIp(ipType string) error {
	inst, err := n.getInstance()
	if err != nil {
		return fmt.Errorf("get instance: %w", err)
	}
	return n.takeIp(inst, ipType)
}

// setIp waits for the instance's new address to show up after an IP rotation
// and updates n.ip. Lightsail assigns it asynchronously, so the instance is
// polled with backoff; n.ip keeps its old value when it never shows up.
func (n *Node) setIp(ipType string) error {
	return backoff.Retry(n.ctx, readyAttempts, readyBaseDelay, readyMaxDelay, func(_ int) error {
		return n.readIp(ipType)
	})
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
func (n *Node) disableDualStack() error {
	n.Logger.Debug("Disable dual-stack network")
	ctx, cancel := n.timeoutCtx()
	defer cancel()
	_, err := n.Svc.SetIpAddressType(ctx, &lightsail.SetIpAddressTypeInput{
		IpAddressType: types.IpAddressTypeIpv4,
		ResourceName:  aws.String(n.name),
		ResourceType:  types.ResourceTypeInstance,
	})
	return err
}

// enableDualStack switches the instance to dual-stack, provisioning an IPv6.
func (n *Node) enableDualStack() error {
	n.Logger.Debug("Enable dual-stack network")
	ctx, cancel := n.timeoutCtx()
	defer cancel()
	_, err := n.Svc.SetIpAddressType(ctx, &lightsail.SetIpAddressTypeInput{
		IpAddressType: types.IpAddressTypeDualstack,
		ResourceName:  aws.String(n.name),
		ResourceType:  types.ResourceTypeInstance,
	})
	return err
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
				// Without the new address there is nothing to probe: rotate again.
				n.Logger.Error(err)
				continue
			}
		case "tcp6":
			if err := n.disableDualStack(); err != nil {
				n.Logger.Error(err)
			}
			if !waitFor(n.ctx, time.Second*3) {
				break outer
			}
			if err := n.enableDualStack(); err != nil {
				n.Logger.Error(err)
			}
			if err := n.setIp("ipv6"); err != nil {
				n.Logger.Error(err)
				continue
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
