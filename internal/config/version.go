package config

import "fmt"

// Build information, set through
// -ldflags "-X ...config.version=... -X ...config.date=...".
var (
	version = "dev"
	date    = "unknown"
)

// AppName is the tool's name, and the directory its config lives in under
// /etc and the home directory.
const AppName = "LightsailMon"

const intro = "An AWS Lightsail monitor service that can auto change blocked IP."

// PrintVersion prints the version banner.
func PrintVersion() {
	fmt.Printf("%s %s, built at %s\n%s\n", AppName, version, date, intro)
}
