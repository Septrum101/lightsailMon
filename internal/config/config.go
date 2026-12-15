package config

type Config struct {
	LogLevel   string
	Interval   int `mapstructure:"Internal"` // the config key keeps its original spelling
	Timeout    int
	Concurrent int
	IPv6       bool
	DDNS       *DDNS
	Notify     *Notify
	Instances  []*Instance `mapstructure:"Nodes"`
}

type Instance struct {
	AccessKeyID     string
	SecretAccessKey string
	Region          string
	Name            string `mapstructure:"InstanceName"`
	Network         []string
	IPv6            bool // also monitor and renew over tcp6, like listing tcp6 in Network
	Domain          string
	Port            int
}

type DDNS struct {
	Enable   bool
	Provider string
	Config   map[string]string
}

type Notify struct {
	Enable   bool
	Provider string
	Config   map[string]string
}
