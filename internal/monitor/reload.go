package monitor

import (
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/Septrum101/lightsailMon/internal/config"
)

// reloadSettle is how long the config file has to stay unchanged after a
// write before it is reloaded.
const reloadSettle = 3 * time.Second

// Run keeps the service running until stop receives: the service is rebuilt
// whenever the config file changes, and the one running at that point is
// closed.
func Run(cfg *config.Config, src *config.Source, stop <-chan os.Signal) error {
	current, err := New(cfg)
	if err != nil {
		return err
	}
	if err := current.Start(); err != nil {
		return err
	}

	// mu guards current, which the reload replaces while Run may be about
	// to close it.
	var mu sync.Mutex
	err = src.OnChange(reloadSettle, func() {
		slog.Info("config file changed, reloading")
		next, err := reload(src)
		if err != nil {
			slog.Error("config reload failed, keeping the previous config", "err", err)
			return
		}

		// The old service is drained before the new one starts, so the two
		// never rotate the same instance at once.
		mu.Lock()
		current.Close()
		current = next
		mu.Unlock()

		if err := next.Start(); err != nil {
			// The previous service is closed by now.
			slog.Error("the reloaded service failed to start, monitoring is stopped", "err", err)
			next.Close()
		}
	})
	if err != nil {
		// Monitoring goes on; only the reload is missing.
		slog.Error("the config file is not watched, changes need a restart", "err", err)
	}

	<-stop
	mu.Lock()
	defer mu.Unlock()
	current.Close()
	_ = src.Close()
	return nil
}

// reload builds a service from the config file as it is now. The running
// one is left alone when that fails, and the error returned.
func reload(src *config.Source) (*Service, error) {
	cfg, err := src.Decode()
	if err != nil {
		return nil, err
	}
	return New(cfg)
}
