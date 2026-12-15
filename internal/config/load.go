package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

// configFile is what the configuration file is called.
const configFile = "config.yml"

// Load reads config.yml from the working directory, /etc/LightsailMon and
// ~/.LightsailMon, the first one that exists, and validates it.
func Load() (*Config, error) {
	dirs := []string{".", "/etc/" + AppName}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, "."+AppName))
	}
	return load(dirs)
}

// load reads configFile in the first of dirs that has it, or says where it
// looked.
func load(dirs []string) (*Config, error) {
	var searched []string
	for _, dir := range dirs {
		file := filepath.Join(dir, configFile)
		if abs, err := filepath.Abs(file); err == nil {
			file = abs
		}
		if _, err := os.Stat(file); err == nil {
			return read(file)
		}
		searched = append(searched, filepath.Dir(file))
	}
	return nil, fmt.Errorf("%s not found in [%s]", configFile, strings.Join(searched, " "))
}

// read decodes the file into a new Config, and validates it.
func read(file string) (*Config, error) {
	data, err := os.ReadFile(file)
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
