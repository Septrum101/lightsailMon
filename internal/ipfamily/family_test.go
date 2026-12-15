package ipfamily

import "testing"

func TestParse(t *testing.T) {
	for _, want := range []Family{IPv4, IPv6} {
		got, err := Parse(string(want))
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", want, err)
		}
		if got != want {
			t.Errorf("Parse(%q) = %q, want %q", want, got, want)
		}
	}

	for _, s := range []string{"", "tcp", "TCP4", "udp4"} {
		if _, err := Parse(s); err == nil {
			t.Errorf("Parse(%q) accepted an unsupported network", s)
		}
	}
}

func TestRecordType(t *testing.T) {
	cases := map[Family]string{IPv4: "A", IPv6: "AAAA"}
	for f, want := range cases {
		if got := f.RecordType(); got != want {
			t.Errorf("%s: RecordType() = %q, want %q", f, got, want)
		}
	}
}
