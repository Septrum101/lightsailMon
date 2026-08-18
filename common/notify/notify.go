package notify

// Notify sends a push notification message.
type Notify interface {
	Send(title string, content string) error
}
