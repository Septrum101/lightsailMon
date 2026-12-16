package monitor

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/Septrum101/lightsailMon/internal/httpclient"
	"github.com/Septrum101/lightsailMon/internal/ipfamily"
)

// gateTransport answers every request with one status, or with an error.
type gateTransport struct {
	status int
	err    error
}

func (g gateTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if g.err != nil {
		return nil, g.err
	}
	return &http.Response{StatusCode: g.status, Body: http.NoBody, Request: r}, nil
}

// TestTheGatePassesInDebugAndFailsAsError covers the level of the two lines
// the connectivity gate leaves. It passes on every cycle, so the line of a
// pass is debug; a failure keeps the cycle from running and is an error.
func TestTheGatePassesInDebugAndFailsAsError(t *testing.T) {
	cases := map[string]struct {
		tr     gateTransport
		online bool
		want   string
	}{
		"passes":     {gateTransport{status: http.StatusOK}, true, `level=DEBUG msg="host can reach the internet"`},
		"bad status": {gateTransport{status: http.StatusForbidden}, false, `level=ERROR msg="connectivity check failed"`},
		"no answer":  {gateTransport{err: errors.New("no route")}, false, `level=ERROR msg="connectivity check failed"`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			s := newTestService(t)
			s.logger = slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug}))
			s.http = map[ipfamily.Family]*httpclient.Client{
				ipfamily.IPv4: httpclient.New(httpclient.Options{Transport: c.tr}),
			}

			if got := s.hostOnline(ipfamily.IPv4); got != c.online {
				t.Fatalf("hostOnline = %t, want %t", got, c.online)
			}

			if logged := out.String(); !strings.Contains(logged, c.want) {
				t.Errorf("the log has no %s:\n%s", c.want, logged)
			}
		})
	}
}
