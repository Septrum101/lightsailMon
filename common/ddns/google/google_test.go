package google

import (
	"testing"
)

func TestRejectsEmptyIP(t *testing.T) {
	g, err := New(map[string]string{
		"googledomain_username": "username",
		"googledomain_password": "password",
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := g.AddUpdateDomainRecords("tcp4", "subdomain.yourdomain.com", ""); err == nil {
		t.Error("expected error for empty IP address")
	}
}

func TestEmptyCache(t *testing.T) {
	g, err := New(map[string]string{})
	if err != nil {
		t.Fatal(err)
	}

	for _, recordType := range []string{"A", "AAAA"} {
		got, err := g.GetDomainRecords(recordType, "subdomain.yourdomain.com")
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", recordType, err)
		}
		if len(got) != 0 {
			t.Errorf("%s: expected empty map, got %v", recordType, got)
		}
	}
}
