package monitor

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	awscreds "github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/lightsail"
	log "github.com/sirupsen/logrus"

	"github.com/Septrum101/lightsailMon/internal/node"
)

// clientFor returns a shared Lightsail client per (region, access key).
func (s *Service) clientFor(region, accessKey, secret string) *lightsail.Client {
	key := region + "|" + accessKey
	s.mu.Lock()
	svc, ok := s.svcCache[key]
	s.mu.Unlock()
	if ok {
		return svc
	}

	cfg, err := awsconfig.LoadDefaultConfig(context.Background(),
		awsconfig.WithRegion(region),
		awsconfig.WithCredentialsProvider(awscreds.NewStaticCredentialsProvider(accessKey, secret, "")),
	)
	if err != nil {
		log.Panic(err)
	}
	svc = lightsail.NewFromConfig(cfg)

	s.mu.Lock()
	s.svcCache[key] = svc
	s.mu.Unlock()
	return svc
}

func (s *Service) changeNodeIps(blockNodes []*node.Node) {
	if len(blockNodes) == 0 {
		return
	}

	// Only tcp4 nodes use the static-IP renewal path. Dedupe by region so a
	// region with several blocked nodes allocates/releases only once.
	svcMap := make(map[string]*lightsail.Client)
	for _, n := range blockNodes {
		if n.Network != "tcp4" {
			continue
		}
		if _, ok := svcMap[n.Region()]; !ok {
			svcMap[n.Region()] = n.Svc
		}
	}

	if len(svcMap) > 0 {
		s.allocateStaticIps(svcMap)
	}

	// handle change block IP
	for i := range blockNodes {
		if !s.acquire() {
			break
		}
		s.wg.Add(1)

		go func(n *node.Node) {
			defer func() {
				s.wg.Done()
				<-s.worker
			}()

			n.RenewIP()
		}(blockNodes[i])
	}
	s.wg.Wait()

	// release static IPs
	for _, svc := range svcMap {
		s.releaseManagedStaticIps(svc)
	}
}

// Release and Allocate Static Ip
func (s *Service) allocateStaticIps(svcMap map[string]*lightsail.Client) {
	ctx, cancel := context.WithTimeout(s.ctx, awsCallTimeout)
	defer cancel()

	for _, svc := range svcMap {
		s.releaseManagedStaticIps(svc)

		log.Debug("Allocate region static IP")
		if _, err := svc.AllocateStaticIp(ctx, &lightsail.AllocateStaticIpInput{
			StaticIpName: aws.String(node.ManagedStaticIpName),
		}); err != nil {
			log.Error(err)
		}
	}
}

// releaseManagedStaticIps releases only the static IPs this tool manages.
func (s *Service) releaseManagedStaticIps(svc *lightsail.Client) {
	log.Debug("Release region static IPs (managed only)")
	ctx, cancel := context.WithTimeout(s.ctx, awsCallTimeout)
	defer cancel()

	var pageToken *string
	for {
		ips, err := svc.GetStaticIps(ctx, &lightsail.GetStaticIpsInput{PageToken: pageToken})
		if err != nil {
			log.Error(err)
			return
		}

		for i := range ips.StaticIps {
			ip := ips.StaticIps[i]
			if aws.ToString(ip.Name) != node.ManagedStaticIpName {
				continue
			}
			if _, err := svc.ReleaseStaticIp(ctx, &lightsail.ReleaseStaticIpInput{StaticIpName: ip.Name}); err != nil {
				log.Error(err)
			}
		}

		if ips.NextPageToken == nil {
			break
		}
		pageToken = ips.NextPageToken
	}
}
