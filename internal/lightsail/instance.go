package lightsail

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/lightsail/types"

	"github.com/Septrum101/lightsailMon/internal/backoff"
	"github.com/Septrum101/lightsailMon/internal/ipfamily"
)

// rotationWait lets Lightsail apply an attach, a detach or an IP address
// type change before the rotation goes on. A variable so that tests can
// skip the wait.
var rotationWait = 3 * time.Second

const (
	// readyAttempts and the delays poll the instance after a rotation until
	// the new address is assigned, for about 30s at most.
	readyAttempts  = 8
	readyBaseDelay = 2 * time.Second
	readyMaxDelay  = 5 * time.Second
)

// ErrNotRotatable reports an address this tool does not rotate: the IPv6 of
// an IPv6-only instance. The only way would be switching its IP address
// type, which changes the instance bundle and with it the billing.
var ErrNotRotatable = errors.New("the instance is IPv6-only, its IPv6 address is not rotated")

// Instance is one Lightsail instance: its IP address type and its public
// addresses as last read, and the operations that rotate them.
type Instance struct {
	client *Client
	name   string
	region string
	logger *slog.Logger

	mu   sync.Mutex
	typ  types.IpAddressType // as of the last read; "" before the first
	ipv4 string
	ipv6 string
}

// NewInstance returns the instance called name in region. Its lines go to
// logger, or to slog's default logger when that is nil.
func NewInstance(client *Client, name, region string, logger *slog.Logger) *Instance {
	if logger == nil {
		logger = slog.Default()
	}
	return &Instance{
		client: client,
		name:   name,
		region: region,
		logger: logger.With("instance", name, "region", region),
	}
}

// Name returns the instance name.
func (i *Instance) Name() string {
	return i.name
}

// Region returns the AWS region the instance is in.
func (i *Instance) Region() string {
	return i.region
}

// Address returns the instance's address of the family as last read, or ""
// when it has none.
func (i *Instance) Address(f ipfamily.Family) string {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.address(f)
}

func (i *Instance) address(f ipfamily.Family) string {
	if f == ipfamily.IPv6 {
		return i.ipv6
	}
	return i.ipv4
}

// addressType returns the IP address type as last read.
func (i *Instance) addressType() types.IpAddressType {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.typ
}

// Refresh re-reads the instance and records its IP address type and its
// addresses; an address the instance no longer has is forgotten.
func (i *Instance) Refresh(ctx context.Context) error {
	inst, err := i.client.getInstance(ctx, i.name)
	if err != nil {
		return err
	}

	i.mu.Lock()
	defer i.mu.Unlock()
	i.typ = inst.IpAddressType
	i.ipv4 = aws.ToString(inst.PublicIpAddress)
	i.ipv6 = ""
	if len(inst.Ipv6Addresses) > 0 {
		i.ipv6 = inst.Ipv6Addresses[0]
	}
	return nil
}

// Resolve makes sure the instance has an address of the family and returns
// it. An IPv4-only instance is switched to dual-stack for an IPv6, so one
// can be assigned. Nothing is changed when the instance simply has no
// address of the family, such as an IPv6-only one asked for IPv4.
func (i *Instance) Resolve(ctx context.Context, f ipfamily.Family) (string, error) {
	if err := i.Refresh(ctx); err != nil {
		return "", err
	}

	if f == ipfamily.IPv6 && i.addressType() == types.IpAddressTypeIpv4 {
		if err := i.enableDualStack(ctx); err != nil {
			return "", fmt.Errorf("enable dual-stack: %w", err)
		}
		if !backoff.Sleep(ctx, rotationWait) {
			return "", ctx.Err()
		}
		if err := i.Refresh(ctx); err != nil {
			return "", err
		}
		if i.addressType() != types.IpAddressTypeDualstack {
			return "", errors.New("the instance is still IPv4-only after enabling dual-stack")
		}
	}

	if ip := i.Address(f); ip != "" {
		return ip, nil
	}
	if f == ipfamily.IPv4 && i.addressType() == types.IpAddressTypeIpv6 {
		return "", errors.New("the instance is IPv6-only, it has no address for tcp4 to monitor")
	}
	return "", fmt.Errorf("the instance has no address for %s assigned yet (ipAddressType %s)", f, i.addressType())
}

// Rotate switches in a new address of the family and returns it once it is
// assigned. How, depends on the instance's IP address type as it is now:
//
//   - IPv4: the managed static IP is attached and detached again.
//   - IPv6 on a dual-stack instance: dual-stack is switched off and on.
//   - IPv6 on an IPv6-only instance: not rotated, see ErrNotRotatable.
func (i *Instance) Rotate(ctx context.Context, f ipfamily.Family) (string, error) {
	// Read first: the type decides how to rotate, and it may have changed
	// since the last read.
	if err := i.Refresh(ctx); err != nil {
		return "", err
	}

	typ := i.addressType()
	var err error
	switch {
	case f == ipfamily.IPv4 && i.Address(f) != "":
		err = i.rotateIPv4(ctx)
	case f == ipfamily.IPv6 && typ == types.IpAddressTypeDualstack:
		err = i.rotateIPv6(ctx)
	case f == ipfamily.IPv6 && typ == types.IpAddressTypeIpv6:
		return "", ErrNotRotatable
	default:
		return "", fmt.Errorf("the instance has no address for %s to rotate (ipAddressType %s)", f, typ)
	}
	if err != nil {
		return "", err
	}
	if err := i.waitAddress(ctx, f); err != nil {
		return "", err
	}
	return i.Address(f), nil
}

// rotateIPv4 swaps the instance's IPv4 for a new dynamic one: a static IP
// attached and detached again leaves the old address behind.
func (i *Instance) rotateIPv4(ctx context.Context) error {
	// One managed static IP per region: rotations there take turns, and
	// the lock is held until it is detached again.
	i.client.staticIPMu.Lock()
	defer i.client.staticIPMu.Unlock()

	i.logger.Debug("attach static IP")
	if err := i.client.attachStaticIP(ctx, i.name, managedStaticIP); err != nil {
		// Logged, not returned: the request may still have gone through,
		// and the check after the rotation tells whether it worked.
		i.logger.Error("attaching the static IP failed", "err", err)
	}
	if !backoff.Sleep(ctx, rotationWait) {
		return ctx.Err()
	}

	i.logger.Debug("detach static IP")
	if err := i.client.detachStaticIP(ctx, managedStaticIP); err != nil {
		i.logger.Error("detaching the static IP failed", "err", err)
	}
	return nil
}

// rotateIPv6 swaps the instance's IPv6 for a new one: dual-stack switched
// off and on again assigns a new address.
func (i *Instance) rotateIPv6(ctx context.Context) error {
	i.logger.Debug("switch to IPv4-only")
	if err := i.client.setIPAddressType(ctx, i.name, types.IpAddressTypeIpv4); err != nil {
		i.logger.Error("switching to IPv4-only failed", "err", err)
	}
	if !backoff.Sleep(ctx, rotationWait) {
		return ctx.Err()
	}

	i.logger.Debug("switch back to dual-stack")
	if err := i.client.setIPAddressType(ctx, i.name, types.IpAddressTypeDualstack); err != nil {
		i.logger.Error("switching back to dual-stack failed", "err", err)
	}
	return nil
}

// enableDualStack switches an IPv4-only instance to dual-stack, which gets
// it an IPv6 address.
func (i *Instance) enableDualStack(ctx context.Context) error {
	i.logger.Debug("enable dual-stack")
	return i.client.setIPAddressType(ctx, i.name, types.IpAddressTypeDualstack)
}

// waitAddress polls the instance until it has an address of the family
// again; Lightsail assigns a new one asynchronously.
func (i *Instance) waitAddress(ctx context.Context, f ipfamily.Family) error {
	return backoff.Retry(ctx, readyAttempts, readyBaseDelay, readyMaxDelay, func(_ int) error {
		if err := i.Refresh(ctx); err != nil {
			return err
		}
		if i.Address(f) == "" {
			return errors.New("address not assigned yet")
		}
		return nil
	})
}
