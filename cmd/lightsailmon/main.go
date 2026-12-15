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

	// init config
	getConfig := config.GetConfig()
	c := new(config.Config)
	if err := getConfig.Unmarshal(c); err != nil {
		log.Panic(err)
	}

	// start service
	s, err := monitor.New(c)
	if err != nil {
		log.Fatal(err)
	}
	s.Start()

	// hot reload configure on config file change
	monitor.Watch(s, c)

	// Running backend
	osSignals := make(chan os.Signal, 1)
	signal.Notify(osSignals, os.Interrupt, os.Kill, syscall.SIGTERM)
	<-osSignals
}
