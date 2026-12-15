// Package ipfamily names the address families a node can be monitored over
// and what each one means for dialing and DNS.
package ipfamily

import "fmt"

// Family is an IP address family. Its value is the network used to dial an
// address of the family, which is also how the config's Network list spells
// it.
type Family string

const (
	IPv4 Family = "tcp4"
	IPv6 Family = "tcp6"
)

// Parse validates a Network value from the config.
func Parse(s string) (Family, error) {
	switch f := Family(s); f {
	case IPv4, IPv6:
		return f, nil
	}
	return "", fmt.Errorf("unsupported network %q: want %s or %s", s, IPv4, IPv6)
}

// RecordType is the DNS record type that holds an address of the family.
func (f Family) RecordType() string {
	if f == IPv6 {
		return "AAAA"
	}
	return "A"
}
