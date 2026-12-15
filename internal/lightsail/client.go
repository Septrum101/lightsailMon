// Package lightsail wraps the Lightsail API this tool needs: reading an
// instance's addresses and rotating them.
package lightsail

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	awscreds "github.com/aws/aws-sdk-go-v2/credentials"
	sdk "github.com/aws/aws-sdk-go-v2/service/lightsail"
	"github.com/aws/aws-sdk-go-v2/service/lightsail/types"
)

// callTimeout bounds each Lightsail API request.
const callTimeout = 10 * time.Second

// Client talks to Lightsail in one region with one set of credentials.
type Client struct {
	svc    *sdk.Client
	region string

	// staticIPMu takes turns for the attach-and-detach part of IPv4
	// rotations: the managed static IP is a single resource per region.
	staticIPMu sync.Mutex
}

// NewClient returns a client for the region and credentials.
func NewClient(ctx context.Context, region, accessKeyID, secretAccessKey string) (*Client, error) {
	cfg, err := awsconfig.LoadDefaultConfig(ctx,
		awsconfig.WithRegion(region),
		awsconfig.WithCredentialsProvider(awscreds.NewStaticCredentialsProvider(accessKeyID, secretAccessKey, "")),
	)
	if err != nil {
		return nil, fmt.Errorf("load the AWS config: %w", err)
	}
	return &Client{svc: sdk.NewFromConfig(cfg), region: region}, nil
}

// Region returns the region the client talks to.
func (c *Client) Region() string {
	return c.region
}

func (c *Client) getInstance(ctx context.Context, name string) (*types.Instance, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	out, err := c.svc.GetInstance(ctx, &sdk.GetInstanceInput{InstanceName: aws.String(name)})
	if err != nil {
		return nil, fmt.Errorf("get instance: %w", err)
	}
	if out.Instance == nil {
		return nil, errors.New("get instance: the response has no instance")
	}
	return out.Instance, nil
}

func (c *Client) setIPAddressType(ctx context.Context, name string, t types.IpAddressType) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	_, err := c.svc.SetIpAddressType(ctx, &sdk.SetIpAddressTypeInput{
		IpAddressType: t,
		ResourceName:  aws.String(name),
		ResourceType:  types.ResourceTypeInstance,
	})
	if err != nil {
		return fmt.Errorf("set the IP address type to %s: %w", t, err)
	}
	return nil
}

func (c *Client) attachStaticIP(ctx context.Context, instance, staticIP string) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	if _, err := c.svc.AttachStaticIp(ctx, &sdk.AttachStaticIpInput{
		InstanceName: aws.String(instance),
		StaticIpName: aws.String(staticIP),
	}); err != nil {
		return fmt.Errorf("attach static IP: %w", err)
	}
	return nil
}

func (c *Client) detachStaticIP(ctx context.Context, staticIP string) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	if _, err := c.svc.DetachStaticIp(ctx, &sdk.DetachStaticIpInput{
		StaticIpName: aws.String(staticIP),
	}); err != nil {
		return fmt.Errorf("detach static IP: %w", err)
	}
	return nil
}
