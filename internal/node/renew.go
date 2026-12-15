package node

import (
	"errors"

	"github.com/Septrum101/lightsailMon/internal/lightsail"
)

// renewAttempts is how often the address is rotated when the node stays
// unreachable after a rotation.
const renewAttempts = 3

// errStillBlocked reports a node that stayed unreachable after all rotations.
var errStillBlocked = errors.New("still blocked after the rotations")

// Resolve makes sure the node knows its address; a no-op once it does. It is
// meant to be called once per cycle, so a node whose address could not be
// read, at boot or after a rotation, recovers without a restart.
func (n *Node) Resolve() error {
	if n.Address() != "" {
		return nil
	}
	_, err := n.instance.Resolve(n.ctx, n.Family)
	return err
}

// Renew rotates the node's address until the node is reachable again, then
// syncs DNS and tells the user. A node whose address is not rotated (see
// lightsail.ErrNotRotatable) is only told about.
func (n *Node) Renew() {
	n.Logger.Warn("rotating the address", "from", n.Address())

	cause := n.rotateUntilReachable()
	if n.ctx.Err() != nil {
		// Shutting down mid-renewal: there is nothing settled to publish.
		return
	}

	// The address may have changed even when the node is still unreachable.
	if err := n.SyncDNS(); err != nil {
		n.Logger.Error("DNS sync failed", "err", err)
	}

	var err error
	switch {
	case cause == nil:
		err = n.notifyRenewed()
	case errors.Is(cause, lightsail.ErrNotRotatable):
		err = n.notifyNotRotatable(cause)
	default:
		err = n.notifyRenewFailed()
	}
	if err != nil {
		n.Logger.Error("notification failed", "err", err)
	}
}

// rotateUntilReachable rotates the address and probes the node, up to
// renewAttempts times. It returns nil once the node answers, otherwise why
// it was not renewed.
func (n *Node) rotateUntilReachable() error {
	for attempt := 1; attempt <= renewAttempts; attempt++ {
		_, err := n.instance.Rotate(n.ctx, n.Family)
		if n.ctx.Err() != nil {
			return n.ctx.Err()
		}
		if errors.Is(err, lightsail.ErrNotRotatable) {
			n.Logger.Error("address not rotated", "reason", err)
			return err
		}
		if err != nil {
			// Without a new address there is nothing to probe: rotate again.
			n.Logger.Error("rotation failed", "attempt", attempt, "attempts", renewAttempts, "err", err)
			continue
		}

		delay, err := n.probe()
		if err != nil {
			n.Logger.Error("still unreachable after rotating", "attempt", attempt, "attempts", renewAttempts, "err", err)
			continue
		}
		n.Logger.Info("reachable after rotation", "attempt", attempt, "ms", delay)
		return nil
	}
	n.Logger.Error("still unreachable, giving up", "attempts", renewAttempts)
	return errStillBlocked
}
