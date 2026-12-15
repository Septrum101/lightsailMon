package monitor

import (
	"time"

	log "github.com/sirupsen/logrus"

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
		log.Error(err)
		return false
	}
	if resp.StatusCode() > 299 {
		log.Error(resp.String())
		return false
	}
	log.WithField("network", f).Infof("Internet reachable: %d ms", time.Since(start).Milliseconds())
	return true
}
