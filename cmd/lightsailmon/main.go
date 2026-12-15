// LightsailMon watches AWS Lightsail instances and rotates the address of
// those that are blocked, keeping their DNS records in sync.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/Septrum101/lightsailMon/internal/config"
	"github.com/Septrum101/lightsailMon/internal/monitor"
)

func main() {
	config.PrintVersion()

	printVersion := flag.Bool("version", false, "show version")
	flag.Parse()
	if *printVersion {
		return
	}

	src, err := config.Load()
	if err != nil {
		fatal(err)
	}
	cfg, err := src.Decode()
	if err != nil {
		fatal(err)
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	if err := monitor.Run(cfg, src, stop); err != nil {
		fatal(err)
	}
}

// fatal reports what stopped the tool and exits. It writes straight to
// stderr: a startup failure has to be seen whatever the log level is.
func fatal(err error) {
	fmt.Fprintf(os.Stderr, "%s: %v\n", config.AppName, err)
	os.Exit(1)
}
