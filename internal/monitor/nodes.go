package monitor

import (
	"time"

	log "github.com/sirupsen/logrus"

	"github.com/Septrum101/lightsailMon/internal/ddns"
	"github.com/Septrum101/lightsailMon/internal/ddns/cloudflare"
	"github.com/Septrum101/lightsailMon/internal/ddns/google"
	"github.com/Septrum101/lightsailMon/internal/node"
	"github.com/Septrum101/lightsailMon/internal/notify"
	"github.com/Septrum101/lightsailMon/internal/notify/pushplus"
	"github.com/Septrum101/lightsailMon/internal/notify/telegram"
)

func (s *Service) buildNodes(isNotify bool, isDDNS bool) []*node.Node {
	// init notifier
	var notifier notify.Sender
	if isNotify {
		switch s.conf.Notify.Provider {
		case "pushplus":
			notifier = &pushplus.PushPlus{Token: s.conf.Notify.Config["pushplus_token"]}
		case "telegram":
			notifier = &telegram.Telegram{
				APIHost: s.conf.Notify.Config["telegram_apihost"],
				ChatID:  s.conf.Notify.Config["telegram_chatid"],
				Token:   s.conf.Notify.Config["telegram_token"],
			}
		}
	}

	// init ddnsCli
	var ddnsCli ddns.Provider
	if isDDNS {
		var err error
		switch s.conf.DDNS.Provider {
		case "cloudflare":
			if ddnsCli, err = cloudflare.New(s.conf.DDNS.Config); err != nil {
				log.Panicln(err)
			}
		case "google":
			if ddnsCli, err = google.New(s.conf.DDNS.Config); err != nil {
				log.Panicln(err)
			}
		}
	}

	var nodes []*node.Node
	for i := range s.conf.Instances {
		cn := s.conf.Instances[i]
		svc := s.clientFor(cn.Region, cn.AccessKeyID, cn.SecretAccessKey)
		newNodes := node.New(s.ctx, cn, svc)
		for ii := range newNodes {
			newNode := newNodes[ii]

			// set ddns client
			if isDDNS {
				newNode.DdnsClient = ddnsCli
			}

			// set notifier
			if isNotify {
				newNode.Notifier = notifier
			}

			// set connection timeout
			if s.conf.Timeout > 0 {
				newNode.Timeout = time.Second * time.Duration(s.conf.Timeout)
			}

			nodes = append(nodes, newNode)
		}
	}

	return nodes
}
