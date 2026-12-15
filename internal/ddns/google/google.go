package google

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-resty/resty/v2"
	log "github.com/sirupsen/logrus"
)

// apiTimeout bounds each Google Domains API request.
const apiTimeout = 10 * time.Second

type Google struct {
	username string
	password string
	lastIpv4 string
	lastIpv6 string
	client   *resty.Client
}

func New(c map[string]string) (*Google, error) {
	g := &Google{
		username: c[strings.ToLower("GOOGLEDOMAIN_USERNAME")],
		password: c[strings.ToLower("GOOGLEDOMAIN_PASSWORD")],
	}

	cli := resty.New()
	cli.SetBasicAuth(g.username, g.password).SetBaseURL("https://domains.google.com").SetTimeout(apiTimeout)
	g.client = cli

	return g, nil
}

func (g *Google) AddUpdateDomainRecords(network string, domain string, ipAddr string) error {
	switch network {
	case "tcp4":
		return g.addUpdateDomainRecords("A", domain, ipAddr)
	case "tcp6":
		return g.addUpdateDomainRecords("AAAA", domain, ipAddr)
	default:
		return errors.New("not support network")
	}
}

func (g *Google) addUpdateDomainRecords(recordType string, domain string, ipAddr string) error {
	if ipAddr == "" {
		return errors.New("IP address is nil")
	}

	switch recordType {
	case "A":
		if g.lastIpv4 == ipAddr {
			// The record already resolves to this address.
			return nil
		}

		if err := g.doRequest(ipAddr, domain); err != nil {
			return err
		}
		g.lastIpv4 = ipAddr
	case "AAAA":
		if g.lastIpv6 == ipAddr {
			// The record already resolves to this address.
			return nil
		}

		if err := g.doRequest(ipAddr, domain); err != nil {
			return err
		}
		g.lastIpv6 = ipAddr
	}
	return nil
}

func (g *Google) doRequest(ipAddr string, domain string) error {
	resp, err := g.client.R().SetQueryParams(map[string]string{
		"myip":     ipAddr,
		"hostname": domain,
	}).Get("/nic/update")
	if err != nil {
		return err
	}
	respStr := resp.String()
	if strings.Contains(respStr, "good") || strings.Contains(respStr, "nochg") {
		log.Printf("[%s] update record success, IP: %s", domain, ipAddr)
	} else {
		return fmt.Errorf("[%s] update record failure, Error: %s", domain, respStr)
	}
	return nil
}

// GetDomainRecords returns the last known address for the record type. Until
// the first successful update there is no cached value, so an empty map is
// returned rather than an error to let the caller perform an initial sync.
func (g *Google) GetDomainRecords(recordType string, domain string) (map[string]bool, error) {
	switch recordType {
	case "A":
		if g.lastIpv4 != "" {
			return map[string]bool{g.lastIpv4: true}, nil
		}
	case "AAAA":
		if g.lastIpv6 != "" {
			return map[string]bool{g.lastIpv6: true}, nil
		}
	}

	return map[string]bool{}, nil
}
