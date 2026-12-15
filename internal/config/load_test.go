package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/spf13/viper"
)

// fileSource returns a source over a config file written from yaml.
func fileSource(t *testing.T, yaml string) (*Source, string) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}

	v := viper.New()
	v.SetConfigFile(path)
	if err := v.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	return &Source{v: v}, path
}

func TestDecodeDropsKeysRemovedFromTheFile(t *testing.T) {
	src, path := fileSource(t, "Ipv6: true\nDDNS:\n  Enable: true\n  Provider: cloudflare\n"+validConfig+"    Ipv6Domain: v6.example.com\n")

	before, err := src.Decode()
	if err != nil {
		t.Fatal(err)
	}
	if !before.IPv6 || !before.DDNS.Enabled() || before.Instances[0].IPv6Domain != "v6.example.com" {
		t.Fatalf("the first file did not decode as expected: %+v", before)
	}

	// Removing keys from the file used to leave their old values in place.
	if err := os.WriteFile(path, []byte(validConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := src.v.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	after, err := src.Decode()
	if err != nil {
		t.Fatal(err)
	}

	if after.IPv6 || after.DDNS.Enabled() || after.Instances[0].IPv6Domain != "" {
		t.Errorf("keys removed from the file survived the reload: %+v", after)
	}
	// What stays in the file still decodes.
	if after.Instances[0].Name != "a" || after.Interval != 300 {
		t.Errorf("instance = %+v, interval = %d; want the file's values kept", after.Instances[0], after.Interval)
	}
}

func TestDecodeRefusesAnUnusableFile(t *testing.T) {
	src, _ := fileSource(t, "Nodes:\n  - InstanceName: a\n")

	if _, err := src.Decode(); err == nil {
		t.Fatal("expected Decode to refuse a config without region, credentials or domain")
	}
}

// TestOnChangeWaitsForTheFileToSettle covers the reload debounce: the writes
// an editor makes in a row must end in one call, not none.
func TestOnChangeWaitsForTheFileToSettle(t *testing.T) {
	src, path := fileSource(t, validConfig)

	calls := make(chan struct{}, 16)
	src.OnChange(200*time.Millisecond, func() {
		calls <- struct{}{}
	})

	// Two quick writes, then quiet: one call.
	for i := 0; i < 2; i++ {
		if err := os.WriteFile(path, []byte(validConfig), 0o644); err != nil {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	expectCalls(t, calls, 1)

	// A later write on its own: one more call.
	if err := os.WriteFile(path, []byte(validConfig+"# touched\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	expectCalls(t, calls, 2)
}

// expectCalls waits for the call n of fn and then checks that no other one
// follows.
func expectCalls(t *testing.T, calls <-chan struct{}, n int) {
	t.Helper()

	select {
	case <-calls:
	case <-time.After(10 * time.Second):
		t.Fatalf("call %d never came", n)
	}
	// A call too many would be a reload before the file settled.
	time.Sleep(700 * time.Millisecond)
	select {
	case <-calls:
		t.Fatalf("got more than %d calls", n)
	default:
	}
}
