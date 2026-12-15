package config

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/spf13/viper"

	"github.com/Septrum101/lightsailMon/internal/ipfamily"
)

// TestExampleConfigIsAccepted keeps the shipped example honest: what it
// shows must load, validate and mean what its comments say.
func TestExampleConfigIsAccepted(t *testing.T) {
	path, err := filepath.Abs("../../release/config.example.yml")
	if err != nil {
		t.Fatal(err)
	}

	v := viper.New()
	v.SetConfigFile(path)
	if err := v.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	c, err := (&Source{v: v}).Decode()
	if err != nil {
		t.Fatalf("the shipped example config is refused: %v", err)
	}

	type want struct {
		families []ipfamily.Family
		v4, v6   string
	}
	byName := map[string]want{
		// A dual-stack instance with a name for each address.
		"Debian-1": {[]ipfamily.Family{ipfamily.IPv4, ipfamily.IPv6}, "node1.test.com", "node1-v6.test.com"},
		// One name, holding an A and an AAAA record.
		"Debian-2": {[]ipfamily.Family{ipfamily.IPv4, ipfamily.IPv6}, "node2.test.com", "node2.test.com"},
		// IPv6-only.
		"Debian-3": {[]ipfamily.Family{ipfamily.IPv6}, "node3.test.com", "node3.test.com"},
		// IPv4-only, Network left out.
		"Debian-4": {[]ipfamily.Family{ipfamily.IPv4}, "node4.test.com", "node4.test.com"},
	}
	if len(c.Instances) != len(byName) {
		t.Fatalf("the example has %d instances, the test knows %d", len(c.Instances), len(byName))
	}
	for _, inst := range c.Instances {
		w, ok := byName[inst.Name]
		if !ok {
			t.Errorf("unknown example instance %q", inst.Name)
			continue
		}
		families, err := inst.Families()
		if err != nil {
			t.Errorf("%s: %v", inst.Name, err)
			continue
		}
		v4, v6 := inst.DomainOf(ipfamily.IPv4), inst.DomainOf(ipfamily.IPv6)
		if !slices.Equal(families, w.families) || v4 != w.v4 || v6 != w.v6 {
			t.Errorf("%s: families %v, A %s, AAAA %s; want %v, %s, %s", inst.Name, families, v4, v6, w.families, w.v4, w.v6)
		}
	}
}
