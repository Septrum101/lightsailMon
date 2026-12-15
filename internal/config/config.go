// Package config loads and validates the configuration file.
package config

import (
	"fmt"
	"slices"

	"github.com/Septrum101/lightsailMon/internal/ipfamily"
)

// Config is the configuration file.
type Config struct {
	LogLevel string
	// Interval is the seconds between two checks. The config key keeps its
	// original spelling, Internal.
	Interval   int `mapstructure:"Internal"`
	Timeout    int // seconds before a dial or a connectivity request gives up
	Concurrent int // how many nodes are checked at once
	// IPv6 switches on the checks over tcp6; the host then needs IPv6
	// connectivity of its own.
	IPv6      bool
	DDNS      *Provider
	Notify    *Provider
	Instances []*Instance `mapstructure:"Nodes"`
}

// Provider is a DDNS or a notification provider: switched on by Enable,
// picked by name, and set up through its own settings.
type Provider struct {
	Enable   bool
	Provider string
	Config   map[string]string
}

// Enabled reports whether the provider is configured and switched on.
func (p *Provider) Enabled() bool {
	return p != nil && p.Enable
}

// Instance is one Lightsail instance together with the names its addresses
// are published under.
type Instance struct {
	AccessKeyID     string
	SecretAccessKey string
	Region          string
	Name            string `mapstructure:"InstanceName"`
	// Network lists the address families to monitor, tcp4 and/or tcp6.
	// It defaults to tcp4 only.
	Network []string
	// IPv6Domain is the name the IPv6 address is published under, as its
	// AAAA record. It defaults to Domain, and setting it also monitors
	// tcp6: a name for the IPv6 address means it is watched.
	IPv6Domain string `mapstructure:"Ipv6Domain"`
	Domain     string
	Port       int
}

// Families returns the address families monitored for the instance, in the
// order they are listed. An invalid or repeated Network entry is an error.
func (i *Instance) Families() ([]ipfamily.Family, error) {
	networks := append([]string(nil), i.Network...)
	if len(networks) == 0 {
		networks = []string{string(ipfamily.IPv4)}
	}
	if i.IPv6Domain != "" && !slices.Contains(networks, string(ipfamily.IPv6)) {
		networks = append(networks, string(ipfamily.IPv6))
	}

	families := make([]ipfamily.Family, 0, len(networks))
	for _, network := range networks {
		f, err := ipfamily.Parse(network)
		if err != nil {
			return nil, fmt.Errorf("instance %s: %w", i.Name, err)
		}
		if slices.Contains(families, f) {
			return nil, fmt.Errorf("instance %s: network %s is listed twice", i.Name, f)
		}
		families = append(families, f)
	}
	return families, nil
}

// DomainOf returns the name the address of the family is published under.
func (i *Instance) DomainOf(f ipfamily.Family) string {
	if f == ipfamily.IPv6 && i.IPv6Domain != "" {
		return i.IPv6Domain
	}
	return i.Domain
}
