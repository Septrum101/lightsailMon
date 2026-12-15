package config

import (
	"slices"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

func TestUnmarshalNodeIpv6Option(t *testing.T) {
	v := viper.New()
	v.SetConfigType("yml")
	if err := v.ReadConfig(strings.NewReader(`
Ipv6: true
Nodes:
  - InstanceName: a
    Network: [tcp4]
    Ipv6: true
  - InstanceName: b
    Network: [tcp4, tcp6]
  - InstanceName: c
    Ipv6: true
`)); err != nil {
		t.Fatal(err)
	}

	var c Config
	if err := v.Unmarshal(&c); err != nil {
		t.Fatal(err)
	}

	// The top-level switch and the per-node option share a name but not a meaning.
	if !c.Ipv6 {
		t.Error("top-level Ipv6 = false, want true")
	}
	if len(c.Nodes) != 3 {
		t.Fatalf("got %d nodes, want 3", len(c.Nodes))
	}
	if !c.Nodes[0].Ipv6 {
		t.Error("node a: Ipv6 = false, want true")
	}
	if c.Nodes[1].Ipv6 {
		t.Error("node b: Ipv6 = true, want false")
	}
	if !slices.Equal(c.Nodes[1].Network, []string{"tcp4", "tcp6"}) {
		t.Errorf("node b: Network = %v, want [tcp4 tcp6]", c.Nodes[1].Network)
	}
	// Network is optional; an omitted one stays empty for networks() to default.
	if len(c.Nodes[2].Network) != 0 {
		t.Errorf("node c: Network = %v, want none", c.Nodes[2].Network)
	}
	if !c.Nodes[2].Ipv6 {
		t.Error("node c: Ipv6 = false, want true")
	}
}
