package config

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"go.yaml.in/yaml/v3"
)

// Source is the configuration file, watched for changes.
type Source struct {
	path    string // the file Load read, as it was found
	watcher *fsnotify.Watcher
}

// configFile is what the configuration file is called.
const configFile = "config.yml"

// Load reads config.yml from the working directory, /etc/LightsailMon and
// ~/.LightsailMon, the first one that exists.
func Load() (*Source, error) {
	dirs := []string{".", "/etc/" + AppName}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, "."+AppName))
	}
	return load(dirs)
}

// load returns the source over configFile in the first of dirs that has it,
// or says where it looked.
func load(dirs []string) (*Source, error) {
	var searched []string
	for _, dir := range dirs {
		file := filepath.Join(dir, configFile)
		if abs, err := filepath.Abs(file); err == nil {
			file = abs
		}
		if _, err := os.Stat(file); err == nil {
			return &Source{path: file}, nil
		}
		searched = append(searched, filepath.Dir(file))
	}
	return nil, fmt.Errorf("%s not found in [%s]", configFile, strings.Join(searched, " "))
}

// Decode reads the file as it is now into a new Config, and validates it.
// Decoding into a new value matters on a reload: keys removed from the file
// must not survive from the config before.
func (s *Source) Decode() (*Config, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return nil, err
	}
	var c Config
	if err := Unmarshal(data, &c); err != nil {
		return nil, err
	}
	if err := Validate(&c); err != nil {
		return nil, err
	}
	return &c, nil
}

// Unmarshal decodes the config file as the tool has always read it:
//
//   - A key matches whatever its case: LogLevel, loglevel and LOGLEVEL are
//     one setting.
//   - A provider setting is a string whatever scalar it is written as.
//   - Network is a list, or the one family when there is only one.
//
// A key that is spelled wrong is ignored, as it always was: Validate says
// what is then missing.
func Unmarshal(data []byte, c *Config) error {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return err
	}
	lowerKeys(&doc)
	return doc.Decode(c)
}

// lowerKeys lowercases every mapping key of the document.
func lowerKeys(n *yaml.Node) {
	if n.Kind == yaml.MappingNode {
		for i := 0; i < len(n.Content); i += 2 {
			n.Content[i].Value = strings.ToLower(n.Content[i].Value)
		}
	}
	for _, child := range n.Content {
		lowerKeys(child)
	}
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

			if _, err := s.Decode(); err != nil {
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
