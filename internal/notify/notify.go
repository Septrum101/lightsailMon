package notify

import (
	"context"
)

// Notify sends a push notification message.
type Notify interface {
	Send(ctx context.Context, title string, content string) error
}
