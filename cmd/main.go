package main

import (
	"flag"
	"os"
	"os/signal"
	"syscall"

	log "github.com/sirupsen/logrus"

	"github.com/Septrum101/lightsailMon/config"
	"github.com/Septrum101/lightsailMon/controller"
)

func main() {
	config.ShowVersion()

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
	s := controller.New(c)
	s.Start()

	// hot reload configure on config file change
	controller.Watch(s, c)

	// Running backend
	osSignals := make(chan os.Signal, 1)
	signal.Notify(osSignals, os.Interrupt, os.Kill, syscall.SIGTERM)
	<-osSignals
}
