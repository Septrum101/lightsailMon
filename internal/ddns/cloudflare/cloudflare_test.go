package cloudflare

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/cloudflare/cloudflare-go"
)

const resultInfo = `"result_info":{"page":1,"per_page":20,"count":1,"total_count":1,"total_pages":1}`

// fakeAPI serves the Cloudflare v4 calls the provider makes: one zone
// holding a single record that points at current, or no record when current
// is empty. It records the writes and the record types listed.
type fakeAPI struct {
	current string
	listed  []string // record types of the ListDNSRecords calls
	updates []string // contents of the record updates received
	created []string // contents of the record creates received
}

func (f *fakeAPI) RoundTrip(r *http.Request) (*http.Response, error) {
	var body string
	switch {
	case r.Method == http.MethodPatch && strings.HasSuffix(r.URL.Path, "/zones/zone1/dns_records/rec1"):
		var params struct {
			Content string `json:"content"`
		}
		if err := json.NewDecoder(r.Body).Decode(&params); err != nil {
			return nil, err
		}
		f.updates = append(f.updates, params.Content)
		body = `{"success":true,"errors":[],"messages":[],"result":{"id":"rec1","content":"` + params.Content + `"}}`
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/zones/zone1/dns_records"):
		var params struct {
			Content string `json:"content"`
		}
		if err := json.NewDecoder(r.Body).Decode(&params); err != nil {
			return nil, err
		}
		f.created = append(f.created, params.Content)
		body = `{"success":true,"errors":[],"messages":[],"result":{"id":"rec1","content":"` + params.Content + `"}}`
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/zones"):
		body = `{"success":true,"errors":[],"messages":[],"result":[{"id":"zone1","name":"yourdomain.com"}],` + resultInfo + `}`
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/zones/zone1/dns_records"):
		recordType := r.URL.Query().Get("type")
		f.listed = append(f.listed, recordType)
		if f.current == "" {
			body = `{"success":true,"errors":[],"messages":[],"result":[],` + resultInfo + `}`
			break
		}
		body = `{"success":true,"errors":[],"messages":[],"result":[{"id":"rec1","type":"` + recordType + `","name":"sub.yourdomain.com","content":"` + f.current + `"}],` + resultInfo + `}`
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

func newTestCloudflare(t *testing.T, current string) (*Cloudflare, *fakeAPI) {
	t.Helper()

	api := &fakeAPI{current: current}
	client, err := cloudflare.New("key", "email", cloudflare.HTTPClient(&http.Client{Transport: api}))
	if err != nil {
		t.Fatal(err)
	}
	return &Cloudflare{client: client}, api
}

func TestSyncSkipsUnchangedIP(t *testing.T) {
	cf, api := newTestCloudflare(t, "203.0.113.7")

	if err := cf.Sync(context.Background(), "A", "sub.yourdomain.com", "203.0.113.7"); err != nil {
		t.Fatalf("unchanged IP must not be an error, got %v", err)
	}
	if len(api.updates) != 0 || len(api.created) != 0 {
		t.Fatalf("expected no write, got updates %v and creates %v", api.updates, api.created)
	}
}

func TestSyncUpdatesChangedIP(t *testing.T) {
	cf, api := newTestCloudflare(t, "192.0.2.1")

	if err := cf.Sync(context.Background(), "A", "sub.yourdomain.com", "203.0.113.7"); err != nil {
		t.Fatal(err)
	}
	if len(api.updates) != 1 || api.updates[0] != "203.0.113.7" || len(api.created) != 0 {
		t.Fatalf("expected one update to 203.0.113.7, got updates %v and creates %v", api.updates, api.created)
	}
}

func TestSyncCreatesMissingRecord(t *testing.T) {
	cf, api := newTestCloudflare(t, "")

	if err := cf.Sync(context.Background(), "A", "sub.yourdomain.com", "203.0.113.7"); err != nil {
		t.Fatal(err)
	}
	if len(api.created) != 1 || api.created[0] != "203.0.113.7" || len(api.updates) != 0 {
		t.Fatalf("expected one create of 203.0.113.7, got creates %v and updates %v", api.created, api.updates)
	}
}

func TestSyncListsTheRequestedRecordType(t *testing.T) {
	cf, api := newTestCloudflare(t, "2001:db8::1")

	if err := cf.Sync(context.Background(), "AAAA", "sub.yourdomain.com", "2001:db8::1"); err != nil {
		t.Fatal(err)
	}
	// Only the AAAA record is compared, so the IPv6 must not count as a drift.
	if len(api.listed) != 1 || api.listed[0] != "AAAA" {
		t.Fatalf("expected one AAAA lookup, got %v", api.listed)
	}
	if len(api.updates) != 0 {
		t.Fatalf("expected no update for a matching AAAA record, got %v", api.updates)
	}
}

func TestSyncRejectsEmptyIP(t *testing.T) {
	cf, _ := newTestCloudflare(t, "192.0.2.1")

	if err := cf.Sync(context.Background(), "A", "sub.yourdomain.com", ""); err == nil {
		t.Error("expected error for empty IP address")
	}
}
