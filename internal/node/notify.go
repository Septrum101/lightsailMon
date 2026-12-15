package node

import (
	"fmt"
	"time"
)

// notifyRenewed tells the user about the node's address. A renewal that ends
// on the address the user already knows is not reported again.
func (n *Node) notifyRenewed() error {
	if n.notifier == nil {
		return nil
	}

	ip := n.Address()
	// Only notify when the IP actually changed from the last known value.
	if n.lastIP != "" && ip == n.lastIP {
		n.Logger.Debug("address unchanged, notification skipped")
		return nil
	}

	if err := n.notify(fmt.Sprintf("IP changed: %s", ip)); err != nil {
		return err
	}
	n.lastIP = ip
	return nil
}

// notifyRenewFailed reports a node that is still unreachable after
// renewAttempts rotations.
func (n *Node) notifyRenewFailed() error {
	return n.notifyFailure(fmt.Sprintf("[%s] Connection block after IP refresh %d times", n.domain, renewAttempts))
}

// notifyNotRotatable reports a blocked node whose address this tool does
// not rotate, with the reason.
func (n *Node) notifyNotRotatable(cause error) error {
	return n.notifyFailure(fmt.Sprintf("[%s] Connection block, IP not refreshed: %v", n.domain, cause))
}

// notifyFailure sends a failure notification, at most once per
// failureNotifyCooldown.
func (n *Node) notifyFailure(content string) error {
	if n.notifier == nil {
		return nil
	}

	if !n.lastFailNotify.IsZero() && time.Since(n.lastFailNotify) < failureNotifyCooldown {
		n.Logger.Debug("failure notification in cooldown, skipped")
		return nil
	}
	n.lastFailNotify = time.Now()
	return n.notify(content)
}

// notify sends content under the node's title.
func (n *Node) notify(content string) error {
	if err := n.notifier.Send(n.ctx, fmt.Sprintf("%s(%s)", n.domain, n.Family), content); err != nil {
		return err
	}
	n.Logger.Info("notification sent", "content", content)
	return nil
}
