package config

import (
	"log/slog"
	"path/filepath"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/spf13/viper"
)

// Source is the configuration file, watched for changes.
type Source struct {
	v       *viper.Viper
	path    string // the file Load read, as it was found
	watcher *fsnotify.Watcher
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
	return &Source{v: v, path: v.ConfigFileUsed()}, nil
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

// OnChange calls fn after the config file changed and then stayed unchanged
// for settle, so the writes an editor makes in a row count as one change. A
// file that cannot be read at that point is logged and left: fn is not
// called, and the previous config stays in effect.
//
// The file is watched itself, next to its directory. A directory watch alone
// misses the usual Docker setup, where the config is bind-mounted into the
// container as a single file: a write on the host only shows on the file's
// inode there, not on the container's directory.
func (s *Source) OnChange(settle time.Duration, fn func()) error {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	s.watcher = watcher

	file := filepath.Clean(s.path)
	if err := watcher.Add(file); err != nil {
		watcher.Close()
		return err
	}
	// The directory only adds the cases where the file is replaced by a new
	// one; going without them is no reason to give up.
	_ = watcher.Add(filepath.Dir(file))

	var (
		timer *time.Timer
		busy  sync.Mutex // one read-and-notify at a time
	)
	settleThen := func() {
		// Follow the file across a replacement, when it is back already.
		_ = watcher.Add(file)

		if timer != nil {
			timer.Stop()
		}
		timer = time.AfterFunc(settle, func() {
			busy.Lock()
			defer busy.Unlock()

			if err := s.v.ReadInConfig(); err != nil {
				slog.Error("config file unreadable, keeping the previous config", "file", file, "err", err)
				return
			}
			fn()
		})
	}

	go func() {
		for {
			select {
			case event, ok := <-watcher.Events:
				if !ok {
					return
				}
				// Only this file, and only events that may have changed it;
				// a chmod alone says nothing about the content.
				if filepath.Clean(event.Name) != file ||
					!event.Has(fsnotify.Write|fsnotify.Create|fsnotify.Rename|fsnotify.Remove) {
					continue
				}
				settleThen()
			case err, ok := <-watcher.Errors:
				if !ok {
					return
				}
				slog.Error("watching the config file failed", "file", file, "err", err)
			}
		}
	}()
	return nil
}

// Close stops watching the file.
func (s *Source) Close() error {
	if s.watcher == nil {
		return nil
	}
	return s.watcher.Close()
}
