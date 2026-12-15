package lightsail

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	sdk "github.com/aws/aws-sdk-go-v2/service/lightsail"
)

// managedStaticIP is the name of the static IP this tool allocates and
// releases again for IPv4 rotations.
const managedStaticIP = "LightsailMon"

// AllocateManagedStaticIP allocates the managed static IP in the client's
// region.
func (c *Client) AllocateManagedStaticIP(ctx context.Context) error {
	// A leftover from an interrupted rotation would make the allocation
	// fail, so it is released first. That is best effort: the allocation
	// reports anything that is still in the way.
	_ = c.ReleaseManagedStaticIP(ctx)

	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	if _, err := c.svc.AllocateStaticIp(ctx, &sdk.AllocateStaticIpInput{
		StaticIpName: aws.String(managedStaticIP),
	}); err != nil {
		return fmt.Errorf("allocate static IP: %w", err)
	}
	return nil
}

// ReleaseManagedStaticIP releases the managed static IP when there is one.
// No other static IP of the account is touched.
func (c *Client) ReleaseManagedStaticIP(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	var pageToken *string
	for {
		page, err := c.svc.GetStaticIps(ctx, &sdk.GetStaticIpsInput{PageToken: pageToken})
		if err != nil {
			return fmt.Errorf("list static IPs: %w", err)
		}

		for i := range page.StaticIps {
			ip := page.StaticIps[i]
			if aws.ToString(ip.Name) != managedStaticIP {
				continue
			}
			if _, err := c.svc.ReleaseStaticIp(ctx, &sdk.ReleaseStaticIpInput{StaticIpName: ip.Name}); err != nil {
				return fmt.Errorf("release static IP: %w", err)
			}
		}

		if page.NextPageToken == nil {
			return nil
		}
		pageToken = page.NextPageToken
	}
}
