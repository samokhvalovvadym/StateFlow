package tray

import (
	"time"

	"github.com/samokhvalovvadym/StateFlow/internal/config"
)

type Actions struct {
	OpenDashboard func()
	ChangeMode    func(config.Mode)
	Restart       func()
	Status        func() (config.Mode, time.Duration)
	Quit          func()
}
