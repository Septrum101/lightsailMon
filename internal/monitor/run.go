package monitor

import (
	"os"

	"github.com/Septrum101/lightsailMon/internal/config"
)

// Run runs the service until stop receives, then closes it.
func Run(cfg *config.Config, stop <-chan os.Signal) error {
	s, err := New(cfg)
	if err != nil {
		return err
	}
	s.Start()

	<-stop
	s.Close()
	return nil
}
