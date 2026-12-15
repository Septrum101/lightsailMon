package monitor

import (
	"time"

	"github.com/fsnotify/fsnotify"
	log "github.com/sirupsen/logrus"

	"github.com/Septrum101/lightsailMon/internal/config"
)

// Watch registers a one-time config hot-reload handler. When config.yml
// changes (debounced 3s), the current service is closed and rebuilt from the
// updated config. Call it exactly once, right after Start.
func Watch(s *Service, c *config.Config) {
	getConfig := config.GetConfig()
	current := s
	lastTime := time.Now()

	getConfig.OnConfigChange(func(e fsnotify.Event) {
		if !time.Now().After(lastTime.Add(time.Second * 3)) {
			lastTime = time.Now()
			return
		}
		lastTime = time.Now()

		log.Println("Config file changed:", e.Name)
		if err := getConfig.Unmarshal(c); err != nil {
			log.Panic(err)
		}
		current.Close()
		next, err := New(c)
		if err != nil {
			log.Panic(err)
		}
		current = next
		current.Start()
	})
	getConfig.WatchConfig()
}
