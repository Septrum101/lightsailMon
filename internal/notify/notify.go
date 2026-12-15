package notify

import (
	"context"
)

// Sender sends a push notification message.
type Sender interface {
	Send(ctx context.Context, title string, content string) error
}
