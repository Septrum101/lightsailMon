package config

import (
	"fmt"
	"log/slog"
	"strings"
)

// ParseLogLevel turns the LogLevel setting into a slog level. slog has no
// trace, fatal or panic level, and no "warning" spelling, so the names the
// setting has always accepted are mapped: trace logs like debug, and fatal
// and panic silence everything a running service would log.
func ParseLogLevel(s string) (slog.Level, error) {
	switch strings.ToLower(s) {
	case "trace":
		return slog.LevelDebug, nil
	case "warning":
		return slog.LevelWarn, nil
	case "fatal", "panic":
		return slog.LevelError + 4, nil
	}

	var level slog.Level
	if err := level.UnmarshalText([]byte(s)); err != nil {
		return 0, fmt.Errorf("not a valid level: %q", s)
	}
	return level, nil
}
