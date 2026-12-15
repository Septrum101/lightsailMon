package monitor

import (
	"log/slog"
	"time"

	"github.com/Septrum101/lightsailMon/internal/ipfamily"
)

// gateURL is fetched over each address family to tell whether this host can
// use it.
const gateURL = "http://www.baidu.com/favicon.ico"

// hostOnline reports whether this host can reach the internet over the
// family. The client retries, so a momentary blip is not a failure.
func (s *Service) hostOnline(f ipfamily.Family) bool {
	start := time.Now()
	resp, err := s.http[f].R().SetContext(s.ctx).Get(gateURL)

	// A check cut short by the shutdown says nothing about the host.
	if s.ctx.Err() != nil {
		return false
	}

	if err != nil {
		slog.Error("connectivity check failed", "network", f, "url", gateURL, "err", err)
		return false
	}
	if resp.StatusCode() > 299 {
		slog.Error("connectivity check failed", "network", f, "url", gateURL, "status", resp.StatusCode())
		return false
	}
	slog.Info("host can reach the internet", "network", f, "ms", time.Since(start).Milliseconds())
	return true
}
