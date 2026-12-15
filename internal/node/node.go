package node

import (
	"context"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/lightsail"
	"github.com/sirupsen/logrus"

	"github.com/Septrum101/lightsailMon/internal/ddns"
	"github.com/Septrum101/lightsailMon/internal/notify"
)

// ManagedStaticIpName is the Lightsail static IP this tool creates and manages.
const ManagedStaticIpName = "LightsailMon"

const (
	awsCallTimeout = 10 * time.Second

	// failureNotifyCooldown limits repeated failure notifications per node.
	failureNotifyCooldown = time.Hour
)

type Node struct {
	Network    string
	Svc        *lightsail.Client
	Timeout    time.Duration
	DdnsClient ddns.Provider
	Notifier   notify.Sender
	Logger     *logrus.Entry

	name           string
	region         string
	ip             string
	lastIP         string
	lastFailNotify time.Time
	port           int
	domain         string
	ctx            context.Context
}

// Region returns the AWS region this node belongs to.
func (n *Node) Region() string {
	return n.region
}

// timeoutCtx returns a short-timeout context derived from the node's parent.
func (n *Node) timeoutCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(n.ctx, awsCallTimeout)
}

// waitFor sleeps for d unless ctx is cancelled; returns false when cancelled.
func waitFor(ctx context.Context, d time.Duration) bool {
	if ctx == nil {
		time.Sleep(d)
		return true
	}

	select {
	case <-time.After(d):
		return true
	case <-ctx.Done():
		return false
	}
}
