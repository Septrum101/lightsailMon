package config

import (
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/spf13/viper"
)

// Source is the configuration file, watched for changes.
type Source struct {
	v *viper.Viper
}

// Load reads config.yml from the working directory, /etc/LightsailMon and
// ~/.LightsailMon, the first one that exists.
func Load() (*Source, error) {
	v := viper.New()
	v.SetConfigName("config")
	v.SetConfigType("yml")
	v.AddConfigPath(".")
	v.AddConfigPath("/etc/" + AppName)
	v.AddConfigPath("$HOME/." + AppName)

	if err := v.ReadInConfig(); err != nil {
		return nil, err
	}
	return &Source{v: v}, nil
}

// Decode reads the file as it was last read into a new Config, and
// validates it. Decoding into a new value matters on a reload: keys removed
// from the file must not survive from the config before.
func (s *Source) Decode() (*Config, error) {
	var c Config
	if err := s.v.Unmarshal(&c); err != nil {
		return nil, err
	}
	if err := Validate(&c); err != nil {
		return nil, err
	}
	return &c, nil
}

// OnChange calls fn after the file changed and then stayed unchanged for
// settle, so the writes an editor makes in a row count as one change.
func (s *Source) OnChange(settle time.Duration, fn func()) {
	var timer *time.Timer
	s.v.OnConfigChange(func(_ fsnotify.Event) {
		// viper delivers the events one at a time, from one goroutine.
		if timer != nil {
			timer.Stop()
		}
		timer = time.AfterFunc(settle, fn)
	})
	s.v.WatchConfig()
}
