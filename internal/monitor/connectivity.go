package monitor

import (
	"fmt"
	"time"

	"log/slog"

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
	if err != nil {
		slog.Error(err.Error())
		return false
	}
	if resp.StatusCode() > 299 {
		slog.Error(resp.String())
		return false
	}
	slog.Default().With("network", f).Info(fmt.Sprintf("Internet reachable: %d ms", time.Since(start).Milliseconds()))
	return true
}
