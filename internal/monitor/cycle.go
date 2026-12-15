package monitor

import (
	"time"

	log "github.com/sirupsen/logrus"

	"github.com/Septrum101/lightsailMon/internal/node"
)

func (s *Service) checkIpv4() bool {
	start := time.Now()
	resp, err := s.cli4.R().Get("http://www.baidu.com/favicon.ico")
	if err != nil {
		log.Error(err)
		return false
	}
	delay := time.Since(start)
	if resp.StatusCode() > 299 {
		log.Error(resp.String())
		return false
	}
	log.WithField("domian", "ipv4.connectivity").Infof("Tcping: %d ms", delay.Milliseconds())
	return true
}

func (s *Service) checkIpv6() bool {
	start := time.Now()
	resp, err := s.cli6.R().Get("http://www.baidu.com")
	if err != nil {
		log.Error(err)
		return false
	}
	delay := time.Since(start)
	if resp.StatusCode() > 299 {
		log.Error(resp.String())
		return false
	}
	log.WithField("domian", "ipv6.connectivity").Infof("Tcping: %d ms", delay.Milliseconds())
	return true
}

func (s *Service) getBlockNodes() []*node.Node {
	nodesChan := make(chan *node.Node)

	// get block nodes
	for i := range s.nodes {
		if !s.acquire() {
			break
		}
		s.wg.Add(1)

		go func(n *node.Node) {
			defer func() {
				<-s.worker
				s.wg.Done()
			}()

			// check host ipv6 is availiable
			if n.Network == "tcp6" && !s.isIpv6 {
				n.Logger.Error("Host's ipv6 network is not supported")
				return
			}

			// self-heal: a node whose boot-time IP resolution failed is retried
			// each cycle so it can be probed and synced without a restart.
			if err := n.RefreshIP(); err != nil {
				n.Logger.Errorf("retry resolve instance IP: %v", err)
			}

			// sync DNS record if a drift is found; counted before launch so the
			// cycle never leaves an untracked goroutine behind.
			s.wg.Add(1)
			go func() {
				defer s.wg.Done()
				if err := n.UpdateDomainIp(); err != nil {
					n.Logger.Errorf("Failed to update domain IP: %v", err)
				}
			}()

			if n.IsBlock() {
				// add to blockNodes channel
				nodesChan <- n
			}
		}(s.nodes[i])
	}

	// wait after all node is checked
	go func() {
		s.wg.Wait()
		close(nodesChan)
	}()

	// read blocked nodes from channel
	var blockedNodes []*node.Node
	for n := range nodesChan {
		blockedNodes = append(blockedNodes, n)
	}

	return blockedNodes
}
