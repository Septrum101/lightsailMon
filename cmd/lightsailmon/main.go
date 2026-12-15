// LightsailMon watches AWS Lightsail instances and rotates the address of
// those that are blocked, keeping their DNS records in sync.
package main

import (
	"flag"
	"os"
	"os/signal"
	"syscall"

	log "github.com/sirupsen/logrus"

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
		log.Fatal(err)
	}
	cfg, err := src.Decode()
	if err != nil {
		log.Fatal(err)
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	if err := monitor.Run(cfg, src, stop); err != nil {
		log.Fatal(err)
	}
}
