package config

import (
	"slices"
	"strings"
	"testing"

	"github.com/Septrum101/lightsailMon/internal/ipfamily"
)

func decode(t *testing.T, yaml string) *Config {
	t.Helper()

	var c Config
	if err := Unmarshal([]byte(yaml), &c); err != nil {
		t.Fatal(err)
	}
	return &c
}

// TestUnmarshalKeepsTheConfigKeys covers the keys whose Go name differs from
// the one in the file, which must keep working as documented.
func TestUnmarshalKeepsTheConfigKeys(t *testing.T) {
	c := decode(t, `
Ipv6: true
Internal: 300
Nodes:
  - InstanceName: a
    Domain: v4.example.com
    Ipv6Domain: v6.example.com
    Network: [tcp4, tcp6]
  - InstanceName: b
`)

	if !c.IPv6 {
		t.Error("Ipv6 = false, want true")
	}
	if c.Interval != 300 {
		t.Errorf("Internal = %d, want 300", c.Interval)
	}
	if len(c.Instances) != 2 {
		t.Fatalf("got %d instances, want 2", len(c.Instances))
	}

	a := c.Instances[0]
	if a.Name != "a" || a.Domain != "v4.example.com" || a.IPv6Domain != "v6.example.com" {
		t.Errorf("instance a = %+v, want its name and both domains", a)
	}
	if !slices.Equal(a.Network, Network{"tcp4", "tcp6"}) {
		t.Errorf("instance a: Network = %v, want [tcp4 tcp6]", a.Network)
	}
	// Network and Ipv6Domain are optional; omitted ones stay empty.
	b := c.Instances[1]
	if len(b.Network) != 0 || b.IPv6Domain != "" {
		t.Errorf("instance b: Network = %v, Ipv6Domain = %q, want neither", b.Network, b.IPv6Domain)
	}
}

// TestUnmarshalMatchesAKeyWhateverItsCase covers how the file has always
// been read: the case of a key made no difference.
func TestUnmarshalMatchesAKeyWhateverItsCase(t *testing.T) {
	c := decode(t, `
LOGLEVEL: warn
internal: 300
NODES:
  - INSTANCENAME: a
    Ipv6Domain: v6.example.com
    network: [tcp4, tcp6]
`)

	if c.LogLevel != "warn" || c.Interval != 300 {
		t.Errorf("LogLevel = %q, Internal = %d; want warn and 300", c.LogLevel, c.Interval)
	}
	if len(c.Instances) != 1 {
		t.Fatalf("got %d instances, want 1", len(c.Instances))
	}
	a := c.Instances[0]
	if a.Name != "a" || a.IPv6Domain != "v6.example.com" || !slices.Equal(a.Network, Network{"tcp4", "tcp6"}) {
		t.Errorf("instance = %+v, want its name, IPv6 domain and network", a)
	}
}

func TestUnmarshalProviders(t *testing.T) {
	c := decode(t, `
DDNS:
  Enable: true
  Provider: cloudflare
  Config:
    CLOUDFLARE_EMAIL: test@test.com
Notify:
  Enable: false
  Provider: telegram
`)
	if !c.DDNS.Enabled() || c.DDNS.Provider != "cloudflare" {
		t.Errorf("DDNS = %+v, want cloudflare enabled", c.DDNS)
	}
	if got := c.DDNS.Config["cloudflare_email"]; got != "test@test.com" {
		t.Errorf("DDNS config keys are not lowercased, got %q", got)
	}
	if c.Notify.Enabled() {
		t.Errorf("Notify = %+v, want disabled", c.Notify)
	}
	if (*Provider)(nil).Enabled() {
		t.Error("a missing provider must not count as enabled")
	}
}

// TestUnmarshalReadsASettingAsText covers a setting written as a number, as
// a Telegram chat id usually is, under a key in upper case.
func TestUnmarshalReadsASettingAsText(t *testing.T) {
	c := decode(t, `
Notify:
  Provider: telegram
  Config:
    TELEGRAM_CHATID: -100
    TELEGRAM_APIHOST: api.telegram.org
`)

	if got := c.Notify.Config["telegram_chatid"]; got != "-100" {
		t.Errorf("TELEGRAM_CHATID = %q, want -100 as text", got)
	}
	if got := c.Notify.Config["telegram_apihost"]; got != "api.telegram.org" {
		t.Errorf("TELEGRAM_APIHOST = %q", got)
	}
}

func TestUnmarshalRefusesASettingThatIsNotASingleValue(t *testing.T) {
	var c Config
	err := Unmarshal([]byte("Notify:\n  Config:\n    TELEGRAM_CHATID:\n      a: b\n"), &c)
	if err == nil || !strings.Contains(err.Error(), "telegram_chatid") {
		t.Fatalf("got %v, want an error that names the setting", err)
	}
}

// TestUnmarshalAcceptsNetworkAsOneValue covers the way the README of earlier
// versions spelled a single family: Network: tcp4.
func TestUnmarshalAcceptsNetworkAsOneValue(t *testing.T) {
	c := decode(t, "Nodes:\n  - InstanceName: a\n    Network: tcp6\n")

	if got := c.Instances[0].Network; !slices.Equal(got, Network{"tcp6"}) {
		t.Errorf("Network = %v, want [tcp6]", got)
	}
}

func TestFamilies(t *testing.T) {
	cases := []struct {
		name string
		inst Instance
		want []ipfamily.Family
	}{
		{"defaults to tcp4", Instance{}, []ipfamily.Family{ipfamily.IPv4}},
		{"as listed", Instance{Network: Network{"tcp6"}}, []ipfamily.Family{ipfamily.IPv6}},
		{"both", Instance{Network: Network{"tcp4", "tcp6"}}, []ipfamily.Family{ipfamily.IPv4, ipfamily.IPv6}},
		{"an IPv6 domain adds tcp6", Instance{IPv6Domain: "v6.example.com"}, []ipfamily.Family{ipfamily.IPv4, ipfamily.IPv6}},
		{"an IPv6 domain with tcp6 listed", Instance{Network: Network{"tcp4", "tcp6"}, IPv6Domain: "v6.example.com"}, []ipfamily.Family{ipfamily.IPv4, ipfamily.IPv6}},
	}
	for _, c := range cases {
		got, err := c.inst.Families()
		if err != nil {
			t.Errorf("%s: unexpected error: %v", c.name, err)
			continue
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: Families = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestFamiliesRejectsBadNetworks(t *testing.T) {
	cases := []struct {
		name string
		inst Instance
	}{
		{"unknown network", Instance{Name: "a", Network: Network{"tcp5"}}},
		{"listed twice", Instance{Name: "a", Network: Network{"tcp4", "tcp4"}}},
	}
	for _, c := range cases {
		if _, err := c.inst.Families(); err == nil {
			t.Errorf("%s: expected an error", c.name)
		}
	}
}

func TestDomainOf(t *testing.T) {
	i := Instance{Domain: "v4.example.com", IPv6Domain: "v6.example.com"}
	if got := i.DomainOf(ipfamily.IPv4); got != "v4.example.com" {
		t.Errorf("IPv4 domain = %q, want v4.example.com", got)
	}
	if got := i.DomainOf(ipfamily.IPv6); got != "v6.example.com" {
		t.Errorf("IPv6 domain = %q, want v6.example.com", got)
	}

	// Without an IPv6 domain both families share Domain.
	i.IPv6Domain = ""
	if got := i.DomainOf(ipfamily.IPv6); got != "v4.example.com" {
		t.Errorf("IPv6 domain = %q, want the shared v4.example.com", got)
	}
}
