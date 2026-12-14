package cloudflare

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/cloudflare/cloudflare-go"
)

const resultInfo = `"result_info":{"page":1,"per_page":20,"count":1,"total_count":1,"total_pages":1}`

// fakeAPI serves the Cloudflare v4 calls the client makes: one zone holding a
// single record that points at current.
type fakeAPI struct {
	current string
	updates []string // contents of the record updates received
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
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/zones"):
		body = `{"success":true,"errors":[],"messages":[],"result":[{"id":"zone1","name":"yourdomain.com"}],` + resultInfo + `}`
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/zones/zone1/dns_records"):
		body = `{"success":true,"errors":[],"messages":[],"result":[{"id":"rec1","type":"A","name":"sub.yourdomain.com","content":"` + f.current + `"}],` + resultInfo + `}`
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

func TestUnchangedIPIsNotAnErrorAndSkipsUpdate(t *testing.T) {
	cf, api := newTestCloudflare(t, "203.0.113.7")

	if err := cf.AddUpdateDomainRecords("tcp4", "sub.yourdomain.com", "203.0.113.7"); err != nil {
		t.Fatalf("unchanged IP must not be an error, got %v", err)
	}
	if len(api.updates) != 0 {
		t.Fatalf("expected no update, got %v", api.updates)
	}
}

func TestChangedIPUpdatesRecord(t *testing.T) {
	cf, api := newTestCloudflare(t, "192.0.2.1")

	if err := cf.AddUpdateDomainRecords("tcp4", "sub.yourdomain.com", "203.0.113.7"); err != nil {
		t.Fatal(err)
	}
	if len(api.updates) != 1 || api.updates[0] != "203.0.113.7" {
		t.Fatalf("expected one update to 203.0.113.7, got %v", api.updates)
	}
}

func TestGetDomainRecords(t *testing.T) {
	cf, _ := newTestCloudflare(t, "203.0.113.7")

	got, err := cf.GetDomainRecords("A", "sub.yourdomain.com")
	if err != nil {
		t.Fatal(err)
	}
	if !got["203.0.113.7"] || len(got) != 1 {
		t.Fatalf("records = %v, want only 203.0.113.7", got)
	}
}
