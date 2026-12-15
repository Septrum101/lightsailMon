package monitor

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Septrum101/lightsailMon/internal/config"
	"github.com/Septrum101/lightsailMon/internal/ddns"
	"github.com/Septrum101/lightsailMon/internal/ddns/cloudflare"
	"github.com/Septrum101/lightsailMon/internal/ddns/google"
	"github.com/Septrum101/lightsailMon/internal/lightsail"
	"github.com/Septrum101/lightsailMon/internal/node"
	"github.com/Septrum101/lightsailMon/internal/notify"
	"github.com/Septrum101/lightsailMon/internal/notify/pushplus"
	"github.com/Septrum101/lightsailMon/internal/notify/telegram"
)

// buildNodes creates the nodes of the config, one per monitored address
// family of every instance.
func (s *Service) buildNodes() ([]*node.Node, error) {
	opt := node.Options{
		ProbeTimeout: time.Duration(s.cfg.Timeout) * time.Second,
		Logger:       s.logger,
	}
	if s.cfg.DDNS.Enabled() {
		ddns, err := newDDNS(s.cfg.DDNS)
		if err != nil {
			return nil, fmt.Errorf("DDNS provider: %w", err)
		}
		opt.DDNS = ddns
	}
	if s.cfg.Notify.Enabled() {
		opt.Notifier = newNotifier(s.cfg.Notify)
	}

	// One Lightsail client per region and credentials.
	clients := map[string]*lightsail.Client{}
	var nodes []*node.Node
	for _, ci := range s.cfg.Instances {
		key := ci.Region + "|" + ci.AccessKeyID
		client, ok := clients[key]
		if !ok {
			var err error
			if client, err = lightsail.NewClient(context.Background(), ci.Region, ci.AccessKeyID, ci.SecretAccessKey); err != nil {
				return nil, fmt.Errorf("region %s: %w", ci.Region, err)
			}
			clients[key] = client
		}
		inst := lightsail.NewInstance(client, ci.Name, ci.Region, s.logger)

		families, err := ci.Families()
		if err != nil {
			return nil, err
		}
		for _, f := range families {
			n := node.New(s.ctx, inst, f, ci.DomainOf(f), ci.Port, opt)
			s.client[n] = client
			if err := n.Resolve(); err != nil {
				n.Logger.Warn("could not resolve the address, retrying next cycle", "err", err)
			}
			nodes = append(nodes, n)
		}
	}
	if len(nodes) == 0 {
		return nil, errors.New("there is no instance to monitor")
	}
	return nodes, nil
}

// newDDNS returns the configured DDNS provider.
func newDDNS(p *config.Provider) (ddns.Provider, error) {
	switch p.Provider {
	case "cloudflare":
		return cloudflare.New(p.Config)
	case "google":
		return google.New(p.Config)
	}
	return nil, fmt.Errorf("unknown provider %q", p.Provider)
}

// newNotifier returns the configured notification sender.
func newNotifier(p *config.Provider) notify.Sender {
	switch p.Provider {
	case "pushplus":
		return &pushplus.PushPlus{Token: p.Config["pushplus_token"]}
	case "telegram":
		return &telegram.Telegram{
			APIHost: p.Config["telegram_apihost"],
			ChatID:  p.Config["telegram_chatid"],
			Token:   p.Config["telegram_token"],
		}
	}
	return nil
}
