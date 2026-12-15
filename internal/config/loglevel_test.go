package config

import (
	"log/slog"
	"testing"
)

func TestParseLogLevel(t *testing.T) {
	// The documented names, the aliases they always had, and slog's own
	// case-insensitivity.
	cases := map[string]slog.Level{
		"debug":   slog.LevelDebug,
		"info":    slog.LevelInfo,
		"warn":    slog.LevelWarn,
		"warning": slog.LevelWarn,
		"error":   slog.LevelError,
		"INFO":    slog.LevelInfo,
		"trace":   slog.LevelDebug,
	}
	for s, want := range cases {
		got, err := ParseLogLevel(s)
		if err != nil {
			t.Errorf("%q: unexpected error: %v", s, err)
			continue
		}
		if got != want {
			t.Errorf("%q: level = %v, want %v", s, got, want)
		}
	}

	// fatal and panic used to leave only the fatal exit message; nothing a
	// running service logs may pass.
	for _, s := range []string{"fatal", "panic"} {
		got, err := ParseLogLevel(s)
		if err != nil {
			t.Errorf("%q: unexpected error: %v", s, err)
			continue
		}
		if got <= slog.LevelError {
			t.Errorf("%q: level = %v, want it to silence errors too", s, got)
		}
	}

	for _, s := range []string{"", "nope", "verbose"} {
		if _, err := ParseLogLevel(s); err == nil {
			t.Errorf("%q: accepted as a level", s)
		}
	}
}
