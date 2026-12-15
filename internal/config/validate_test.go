package config

import (
	"strings"
	"testing"
)

// validConfig is the smallest config that passes validation; the tests break
// it one line at a time.
const validConfig = `LogLevel: info
Internal: 300
Concurrent: 20
Nodes:
  - AccessKeyID: key
    SecretAccessKey: secret
    Region: ap-northeast-1
    InstanceName: a
    Domain: a.example.com
    Port: 8080
`

// withLine returns validConfig with one line replaced.
func withLine(old, new string) string {
	return strings.Replace(validConfig, old, new, 1)
}

func TestValidateAcceptsAMinimalConfig(t *testing.T) {
	if err := Validate(decode(t, validConfig)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidateReportsUnusableSettings(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		want string
	}{
		{"log level", withLine("LogLevel: info", "LogLevel: nope"), "LogLevel"},
		{"interval", withLine("Internal: 300", "Internal: 0"), "Internal"},
		{"concurrency", withLine("Concurrent: 20", "Concurrent: 0"), "Concurrent"},
		{"unknown DDNS provider", validConfig + "DDNS:\n  Enable: true\n  Provider: nope\n", "DDNS.Provider"},
		{"unknown notifier", validConfig + "Notify:\n  Enable: true\n  Provider: nope\n", "Notify.Provider"},
	}
	for _, c := range cases {
		if err := Validate(decode(t, c.yaml)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Validate error = %v, want it to mention %q", c.name, err, c.want)
		}
	}

	// A disabled provider may name anyone.
	disabled := validConfig + "DDNS:\n  Enable: false\n  Provider: nope\n"
	if err := Validate(decode(t, disabled)); err != nil {
		t.Errorf("a disabled DDNS provider must not be validated: %v", err)
	}
}

func TestValidateReportsAnEmptyNodeList(t *testing.T) {
	if err := Validate(decode(t, "LogLevel: info\nInternal: 300\nConcurrent: 20\nNodes: []\n")); err == nil ||
		!strings.Contains(err.Error(), "Nodes") {
		t.Errorf("Validate error = %v, want it to mention Nodes", err)
	}
}

func TestValidateReportsUnusableInstances(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		want string
	}{
		{"no name", withLine("InstanceName: a", "InstanceName: \"\""), "InstanceName"},
		{"no region", withLine("Region: ap-northeast-1", "Region: \"\""), "Region"},
		{"no credentials", withLine("AccessKeyID: key", "AccessKeyID: \"\""), "AccessKeyID"},
		{"no domain", withLine("Domain: a.example.com", "Domain: \"\""), "Domain"},
		{"no port", withLine("Port: 8080", "Port: 0"), "Port"},
		{"unknown network", withLine("Port: 8080", "Port: 8080\n    Network: [tcp5]"), "tcp5"},
	}
	for _, c := range cases {
		if err := Validate(decode(t, c.yaml)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Validate error = %v, want it to mention %q", c.name, err, c.want)
		}
	}
}
