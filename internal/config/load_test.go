package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// configDir returns a directory holding a config file written from yaml.
func configDir(t *testing.T, yaml string) string {
	t.Helper()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, configFile), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestLoadTakesTheFirstDirThatHasTheFile covers the search: the first of the
// dirs with config.yml wins, and without one the error says where it looked.
func TestLoadTakesTheFirstDirThatHasTheFile(t *testing.T) {
	empty := t.TempDir()
	_, err := load([]string{empty})
	if err == nil {
		t.Fatal("found a config where there is none")
	}
	for _, want := range []string{configFile, empty} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error does not name %q: %v", want, err)
		}
	}

	first := configDir(t, withLine("Internal: 300", "Internal: 301"))
	cfg, err := load([]string{empty, first, configDir(t, validConfig)})
	if err != nil {
		t.Fatal(err)
	}
	// The first file's interval, not the second's.
	if cfg.Interval != 301 || cfg.Instances[0].Name != "a" {
		t.Errorf("loaded interval %d and instance %q, want 301 and a", cfg.Interval, cfg.Instances[0].Name)
	}
}

// TestLoadRefusesAFileThatDoesNotDecode covers YAML that is not whole.
func TestLoadRefusesAFileThatDoesNotDecode(t *testing.T) {
	_, err := load([]string{configDir(t, "Nodes: [unclosed")})
	if err == nil || !strings.Contains(err.Error(), "line") {
		t.Fatalf("got %v, want an error that names the line", err)
	}
}

// TestLoadRefusesAnUnusableFile covers a file that decodes but is no config
// to run on.
func TestLoadRefusesAnUnusableFile(t *testing.T) {
	if _, err := load([]string{configDir(t, "Nodes:\n  - InstanceName: a\n")}); err == nil {
		t.Fatal("expected a config without region, credentials or domain to be refused")
	}
}
