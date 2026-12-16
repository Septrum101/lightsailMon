package cloudflare

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"testing"

	"github.com/cloudflare/cloudflare-go"
)

const resultInfo = `"result_info":{"page":1,"per_page":20,"count":1,"total_count":1,"total_pages":1}`

// fakeAPI serves the Cloudflare v4 calls the provider makes and records
// them: the zones it lists, the record types and zones it looks records up
// for, and the writes.
type fakeAPI struct {
	zones   map[string]string // zone ID -> zone name
	current string            // content of the single record every zone holds; "" for none

	lists     int      // ListZones calls
	listed    []string // "type zoneID" of every ListDNSRecords call
	updates   []string // contents of the record updates received
	created   []string // contents of the record creates received
	createsIn []string // zone IDs of the record creates received
}

// newTestCloudflare returns a provider over api, with short waits nowhere
// needed and one record pointing at current in the zone yourdomain.com.
func newTestCloudflare(t *testing.T, api *fakeAPI) *Cloudflare {
	t.Helper()

	client, err := cloudflare.New("key", "email", cloudflare.HTTPClient(&http.Client{Transport: api}))
	if err != nil {
		t.Fatal(err)
	}
	return &Cloudflare{client: client}
}

// oneZone is the zone layout most tests need: yourdomain.com as zone1.
func oneZone() *fakeAPI {
	return &fakeAPI{zones: map[string]string{"zone1": "yourdomain.com"}}
}

func (f *fakeAPI) RoundTrip(r *http.Request) (*http.Response, error) {
	var body string
	switch {
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/zones"):
		f.lists++
		ids := make([]string, 0, len(f.zones))
		for id := range f.zones {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		zones := make([]string, len(ids))
		for i, id := range ids {
			zones[i] = `{"id":"` + id + `","name":"` + f.zones[id] + `"}`
		}
		body = `{"success":true,"errors":[],"messages":[],"result":[` + strings.Join(zones, ",") + `],` + resultInfo + `}`
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/dns_records"):
		zoneID := zoneOf(r.URL.Path)
		recordType := r.URL.Query().Get("type")
		f.listed = append(f.listed, recordType+" "+zoneID)
		if f.current == "" {
			body = `{"success":true,"errors":[],"messages":[],"result":[],` + resultInfo + `}`
			break
		}
		body = `{"success":true,"errors":[],"messages":[],"result":[{"id":"rec1","type":"` + recordType + `","name":"sub.yourdomain.com","content":"` + f.current + `"}],` + resultInfo + `}`
	case r.Method == http.MethodPatch && strings.HasSuffix(r.URL.Path, "/dns_records/rec1"):
		f.updates = append(f.updates, content(r))
		body = `{"success":true,"errors":[],"messages":[],"result":{"id":"rec1"}}`
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/dns_records"):
		f.created = append(f.created, content(r))
		f.createsIn = append(f.createsIn, zoneOf(r.URL.Path))
		body = `{"success":true,"errors":[],"messages":[],"result":{"id":"rec1"}}`
	default:
		return nil, fmt.Errorf("unexpected call: %s %s", r.Method, r.URL)
	}

	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    r,
	}, nil
}

// zoneOf returns the zone ID of a request path below /zones/<ID>.
func zoneOf(path string) string {
	zones := path[:strings.Index(path, "/dns_records")]
	return zones[strings.LastIndex(zones, "/")+1:]
}

// content reads the content of a record write.
func content(r *http.Request) string {
	var params struct {
		Content string `json:"content"`
	}
	_ = json.NewDecoder(r.Body).Decode(&params)
	return params.Content
}

// captureLogs sends the debug log, this package's lines among them, to the
// buffer it returns.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()

	var out bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &out
}

func TestSyncSkipsUnchangedIP(t *testing.T) {
	api := oneZone()
	api.current = "203.0.113.7"
	cf := newTestCloudflare(t, api)

	if err := cf.Sync(context.Background(), "A", "sub.yourdomain.com", "203.0.113.7"); err != nil {
		t.Fatalf("unchanged IP must not be an error, got %v", err)
	}
	if len(api.updates) != 0 || len(api.created) != 0 {
		t.Fatalf("expected no write, got updates %v and creates %v", api.updates, api.created)
	}
}

func TestSyncUpdatesChangedIP(t *testing.T) {
	api := oneZone()
	api.current = "192.0.2.1"
	cf := newTestCloudflare(t, api)

	if err := cf.Sync(context.Background(), "A", "sub.yourdomain.com", "203.0.113.7"); err != nil {
		t.Fatal(err)
	}
	if len(api.updates) != 1 || api.updates[0] != "203.0.113.7" || len(api.created) != 0 {
		t.Fatalf("expected one update to 203.0.113.7, got updates %v and creates %v", api.updates, api.created)
	}
}

func TestSyncCreatesMissingRecord(t *testing.T) {
	api := oneZone()
	cf := newTestCloudflare(t, api)

	if err := cf.Sync(context.Background(), "A", "sub.yourdomain.com", "203.0.113.7"); err != nil {
		t.Fatal(err)
	}
	if len(api.created) != 1 || api.created[0] != "203.0.113.7" || len(api.updates) != 0 {
		t.Fatalf("expected one create of 203.0.113.7, got creates %v and updates %v", api.created, api.updates)
	}
}

func TestSyncListsTheRequestedRecordType(t *testing.T) {
	api := oneZone()
	api.current = "2001:db8::1"
	cf := newTestCloudflare(t, api)

	if err := cf.Sync(context.Background(), "AAAA", "sub.yourdomain.com", "2001:db8::1"); err != nil {
		t.Fatal(err)
	}
	// Only the AAAA record is compared, so the IPv6 must not count as a drift.
	if len(api.listed) != 1 || api.listed[0] != "AAAA zone1" {
		t.Fatalf("expected one AAAA lookup, got %v", api.listed)
	}
	if len(api.updates) != 0 {
		t.Fatalf("expected no update for a matching AAAA record, got %v", api.updates)
	}
}

func TestSyncRejectsEmptyIP(t *testing.T) {
	cf := newTestCloudflare(t, oneZone())

	if err := cf.Sync(context.Background(), "A", "sub.yourdomain.com", ""); err == nil {
		t.Error("expected error for empty IP address")
	}
}

// TestSyncLogsItsOutcome covers the line a sync leaves. Every outcome used to
// pass in silence, where the Google provider logs its success. A write is
// news and is info; a record that needed nothing comes every cycle and is
// debug.
func TestSyncLogsItsOutcome(t *testing.T) {
	cases := map[string]struct {
		current string   // the content of the record before the sync; "" for none
		level   string   // the level the line is expected at
		want    []string // what the log is expected to say
	}{
		"unchanged": {"203.0.113.7", "DEBUG", []string{"DNS record is up to date"}},
		"updated":   {"192.0.2.1", "INFO", []string{"DNS record updated", "from=192.0.2.1"}},
		"created":   {"", "INFO", []string{"DNS record created"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			out := captureLogs(t)
			api := oneZone()
			api.current = c.current
			cf := newTestCloudflare(t, api)

			if err := cf.Sync(context.Background(), "A", "sub.yourdomain.com", "203.0.113.7"); err != nil {
				t.Fatal(err)
			}

			logged := out.String()
			if got := strings.Count(logged, "msg="); got != 1 {
				t.Errorf("the sync left %d lines, want one:\n%s", got, logged)
			}
			want := append(c.want, "level="+c.level, "domain=sub.yourdomain.com", "ip=203.0.113.7")
			for _, w := range want {
				if !strings.Contains(logged, w) {
					t.Errorf("the log has no %q:\n%s", w, logged)
				}
			}
		})
	}
}

// TestZonesAreListedOnce covers the cache: every sync used to list all the
// zones of the account before touching a record.
func TestZonesAreListedOnce(t *testing.T) {
	api := oneZone()
	cf := newTestCloudflare(t, api)

	for _, name := range []string{"a.yourdomain.com", "b.yourdomain.com", "c.yourdomain.com"} {
		if err := cf.Sync(context.Background(), "A", name, "203.0.113.7"); err != nil {
			t.Fatal(err)
		}
	}
	if api.lists != 1 {
		t.Fatalf("listed the zones %d times, want once", api.lists)
	}
	if len(api.created) != 3 {
		t.Fatalf("created %d records, want 3", len(api.created))
	}
}

// TestZoneMatchNeedsALabelBoundary covers a substring match that took
// notyourdomain.com for a name in yourdomain.com.
func TestZoneMatchNeedsALabelBoundary(t *testing.T) {
	api := oneZone()
	cf := newTestCloudflare(t, api)

	err := cf.Sync(context.Background(), "A", "sub.notyourdomain.com", "203.0.113.7")
	if err == nil || !strings.Contains(err.Error(), "no zone") {
		t.Fatalf("expected no zone to cover the name, got %v", err)
	}
	if len(api.created) != 0 {
		t.Fatalf("a record was created in a zone the name does not belong to: %v", api.created)
	}
}

func TestZoneMatchTakesTheLongestZone(t *testing.T) {
	api := oneZone()
	api.zones["zone2"] = "sub.yourdomain.com"
	cf := newTestCloudflare(t, api)

	for name, zone := range map[string]string{"a.sub.yourdomain.com": "zone2", "a.yourdomain.com": "zone1"} {
		if err := cf.Sync(context.Background(), "A", name, "203.0.113.7"); err != nil {
			t.Fatal(err)
		}
		if len(api.createsIn) == 0 || api.createsIn[len(api.createsIn)-1] != zone {
			t.Errorf("%s: record created in zone %v, want %s", name, api.createsIn, zone)
		}
	}
}

func TestZoneMatchIgnoresCaseAndATrailingDot(t *testing.T) {
	api := oneZone()
	cf := newTestCloudflare(t, api)

	if err := cf.Sync(context.Background(), "A", "A.Sub.YourDomain.com.", "203.0.113.7"); err != nil {
		t.Fatal(err)
	}
	if len(api.created) != 1 {
		t.Fatalf("expected the record created, got %v", api.created)
	}
}

// TestZoneCacheIsRefreshedOnAMiss covers a zone that was added after the
// zones were listed.
func TestZoneCacheIsRefreshedOnAMiss(t *testing.T) {
	api := oneZone()
	cf := newTestCloudflare(t, api)

	if err := cf.Sync(context.Background(), "A", "a.newdomain.com", "203.0.113.7"); err == nil {
		t.Fatal("expected an error while the zone is unknown")
	}

	api.zones["zone9"] = "newdomain.com"
	if err := cf.Sync(context.Background(), "A", "a.newdomain.com", "203.0.113.7"); err != nil {
		t.Fatal(err)
	}
	if api.lists != 2 {
		t.Fatalf("listed the zones %d times, want twice: before and after the zone appeared", api.lists)
	}
	if got := api.createsIn; len(got) != 1 || got[0] != "zone9" {
		t.Fatalf("record created in zones %v, want zone9", got)
	}
}

func TestMatchZone(t *testing.T) {
	zones := []cloudflare.Zone{{ID: "root", Name: "example.com"}, {ID: "sub", Name: "sub.example.com"}, {ID: "other", Name: "notexample.com"}}

	cases := map[string]string{
		"example.com":       "root", // the zone itself
		"a.example.com":     "root",
		"b.a.example.com":   "root",
		"a.sub.example.com": "sub", // the longest zone wins
		"sub.example.com":   "sub",
		"A.EXAMPLE.COM":     "root", // case-insensitive
		"a.example.com.":    "root", // a trailing dot is fine
	}
	for name, want := range cases {
		if got, ok := matchZone(zones, name); !ok || got != want {
			t.Errorf("matchZone(%q) = %q, %t; want %q", name, got, ok, want)
		}
	}

	for _, name := range []string{"example.org", "", "xexample.com", "a.xexample.com", "subexample.com"} {
		if got, ok := matchZone(zones, name); ok {
			t.Errorf("matchZone(%q) = %q, want no zone", name, got)
		}
	}
}
