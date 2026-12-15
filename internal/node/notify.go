package node

import (
	"errors"
	"fmt"
	"time"
)

// pushMessage sends a notification, skipping success repeats when the IP did
// not change and throttling repeated failures.
func (n *Node) pushMessage(isSuccess bool) error {
	if n.Notifier == nil {
		return errors.New("notifier is null")
	}

	if isSuccess {
		// Only notify when the IP actually changed from the last known value.
		if n.lastIP != "" && n.ip == n.lastIP {
			n.Logger.Debug("IP unchanged, skip success notification")
			return nil
		}
		n.lastIP = n.ip

		if err := n.Notifier.Send(n.ctx, n.domain+"("+n.Network+")", fmt.Sprintf("IP changed: %s", n.ip)); err != nil {
			return err
		}
	} else {
		// Throttle repeated failure notifications.
		if !n.lastFailNotify.IsZero() && time.Since(n.lastFailNotify) < failureNotifyCooldown {
			n.Logger.Debug("Failure notification in cooldown, skip")
			return nil
		}
		n.lastFailNotify = time.Now()

		if err := n.Notifier.Send(n.ctx, n.domain+"("+n.Network+")", fmt.Sprintf("[%s] Connection block after IP refresh 3 times", n.domain)); err != nil {
			return err
		}
	}

	n.Logger.Info("Push message success")
	return nil
}
