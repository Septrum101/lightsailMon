package ddns

type Client interface {
	// AddUpdateDomainRecords updates DNS records so that domain resolves to ipAddr.
	AddUpdateDomainRecords(network string, domain string, ipAddr string) error
	GetDomainRecords(recordType string, domain string) (domains map[string]bool, err error)
}
