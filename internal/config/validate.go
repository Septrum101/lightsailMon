package config

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	log "github.com/sirupsen/logrus"
)

// Validate reports what makes the config unusable, so that it is refused up
// front instead of failing on every cycle. Messages name the keys as they
// are spelled in the file.
func Validate(c *Config) error {
	if _, err := log.ParseLevel(c.LogLevel); err != nil {
		return fmt.Errorf("LogLevel: %w", err)
	}
	if c.Interval <= 0 {
		return errors.New("Internal must be the seconds between two checks")
	}
	if c.Concurrent < 1 {
		return errors.New("Concurrent must be at least 1")
	}
	if len(c.Instances) == 0 {
		return errors.New("Nodes needs at least one instance")
	}
	for i, inst := range c.Instances {
		if err := inst.validate(); err != nil {
			return fmt.Errorf("node %d: %w", i+1, err)
		}
	}
	if err := c.DDNS.validate("DDNS", "cloudflare", "google"); err != nil {
		return err
	}
	return c.Notify.validate("Notify", "pushplus", "telegram")
}

func (i *Instance) validate() error {
	switch {
	case i.Name == "":
		return errors.New("InstanceName is missing")
	case i.Region == "":
		return errors.New("Region is missing")
	case i.AccessKeyID == "" || i.SecretAccessKey == "":
		return errors.New("AccessKeyID and SecretAccessKey are missing")
	case i.Domain == "":
		return errors.New("Domain is missing")
	case i.Port < 1 || i.Port > 65535:
		return errors.New("Port must be between 1 and 65535")
	}
	_, err := i.Families()
	return err
}

func (p *Provider) validate(kind string, providers ...string) error {
	if !p.Enabled() || slices.Contains(providers, p.Provider) {
		return nil
	}
	return fmt.Errorf("%s.Provider: unknown provider %q, want one of %s", kind, p.Provider, strings.Join(providers, ", "))
}
