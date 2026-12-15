package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fileSource returns a source over a config file written from yaml, and the
// file's path.
func fileSource(t *testing.T, yaml string) (*Source, string) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	return &Source{path: path}, path
}

// watchOnChange starts watching with a short settle and returns the channel
// that counts the calls.
func watchOnChange(t *testing.T, src *Source) <-chan struct{} {
	t.Helper()

	calls := make(chan struct{}, 16)
	if err := src.OnChange(200*time.Millisecond, func() {
		calls <- struct{}{}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = src.Close() })
	return calls
}

func write(t *testing.T, path, yaml string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestLoadTakesTheFirstDirThatHasTheFile covers the search: the first of the
// dirs with config.yml wins, and without one the error says where it looked.
func TestLoadTakesTheFirstDirThatHasTheFile(t *testing.T) {
	empty, has := t.TempDir(), t.TempDir()

	src, err := load([]string{empty, has})
	if err == nil {
		t.Fatalf("found %q where there is no %s", src.path, configFile)
	}
	for _, want := range []string{configFile, empty, has} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error does not name %q: %v", want, err)
		}
	}

	file := filepath.Join(has, configFile)
	write(t, file, validConfig)
	src, err = load([]string{empty, has})
	if err != nil {
		t.Fatal(err)
	}
	if src.path != file {
		t.Fatalf("loaded %q, want the first dir with the file: %q", src.path, file)
	}
	cfg, err := src.Decode()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Interval != 300 || cfg.Instances[0].Name != "a" {
		t.Errorf("loaded interval %d and instance %q", cfg.Interval, cfg.Instances[0].Name)
	}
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
	write(t, path, validConfig)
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
	calls := watchOnChange(t, src)

	// Two quick writes, then quiet: one call.
	for i := 0; i < 2; i++ {
		write(t, path, validConfig)
		time.Sleep(50 * time.Millisecond)
	}
	expectCalls(t, calls, 1)

	// A later write on its own: one more call.
	write(t, path, validConfig+"# touched\n")
	expectCalls(t, calls, 2)
}

func TestOnChangeIgnoresOtherFilesInTheDirectory(t *testing.T) {
	src, path := fileSource(t, validConfig)
	calls := watchOnChange(t, src)

	write(t, filepath.Join(filepath.Dir(path), "notes.txt"), "not the config")
	write(t, path+".bak", validConfig)

	select {
	case <-calls:
		t.Fatal("a write next to the config file must not count as a change")
	case <-time.After(700 * time.Millisecond):
	}
}

func TestOnChangeKeepsThePreviousConfigWhileTheFileIsUnreadable(t *testing.T) {
	src, path := fileSource(t, validConfig)
	calls := watchOnChange(t, src)

	// Half-written YAML must not reload anything.
	write(t, path, "Nodes: [unclosed")
	select {
	case <-calls:
		t.Fatal("an unreadable config file must not be handed over")
	case <-time.After(700 * time.Millisecond):
	}

	write(t, path, validConfig+"# fixed\n")
	expectCalls(t, calls, 1)
}

// TestOnChangeFollowsAReplacedFile covers the editors that save by writing a
// new file and renaming it over the old one.
func TestOnChangeFollowsAReplacedFile(t *testing.T) {
	src, path := fileSource(t, validConfig)
	calls := watchOnChange(t, src)

	tmp := path + ".tmp"
	write(t, path+".tmp", validConfig+"# replaced\n")
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
	expectCalls(t, calls, 1)

	// The watch has to be on the new file by now.
	write(t, path, validConfig+"# edited in place\n")
	expectCalls(t, calls, 2)
}

func TestOnChangeWithoutTheFileIsAnError(t *testing.T) {
	src := &Source{path: filepath.Join(t.TempDir(), "missing.yml")}

	err := src.OnChange(time.Second, func() {})
	if err == nil {
		t.Fatal("expected an error for a file that cannot be watched")
	}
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
