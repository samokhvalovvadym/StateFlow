//go:build windows

package tray

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"sync"
	"time"

	"github.com/getlantern/systray"
	"github.com/samokhvalovvadym/StateFlow/internal/config"
	"github.com/samokhvalovvadym/StateFlow/internal/version"
)

func Run(actions Actions, ready chan<- struct{}) {
	var readyOnce sync.Once
	signalReady := func() {
		readyOnce.Do(func() { close(ready) })
	}
	systray.Run(func() {
		systray.SetIcon(icon())
		systray.SetTitle("StateFlow " + version.Current)
		systray.SetTooltip("StateFlow - open the mode dashboard")

		status := systray.AddMenuItem("Mode: Work (00:00:00)", "Current mode and session duration")
		status.Disable()
		open := systray.AddMenuItem("Open Control Panel", "Open StateFlow dashboard")
		work := systray.AddMenuItem("Work", "Switch to Work mode")
		coding := systray.AddMenuItem("Coding", "Switch to Coding mode")
		gaming := systray.AddMenuItem("Gaming", "Switch to Gaming mode")
		systray.AddSeparator()
		restart := systray.AddMenuItem("Restart", "Close and relaunch StateFlow")
		exit := systray.AddMenuItem("Quit", "Exit StateFlow")
		mode, elapsed := actions.Status()
		status.SetTitle(fmt.Sprintf("Mode: %s (%s)", title(mode), clock(elapsed)))
		syncChecked(mode, work, coding, gaming)
		signalReady()

		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-open.ClickedCh:
				go actions.OpenDashboard()
			case <-work.ClickedCh:
				selectMode(config.Work, actions.ChangeMode)
			case <-coding.ClickedCh:
				selectMode(config.Coding, actions.ChangeMode)
			case <-gaming.ClickedCh:
				selectMode(config.Gaming, actions.ChangeMode)
			case <-restart.ClickedCh:
				go actions.Restart()
			case <-exit.ClickedCh:
				actions.Quit()
				systray.Quit()
				return
			case <-ticker.C:
				mode, elapsed := actions.Status()
				status.SetTitle(fmt.Sprintf("Mode: %s (%s)", title(mode), clock(elapsed)))
				syncChecked(mode, work, coding, gaming)
			}
		}
	}, func() {
		actions.Quit()
		signalReady()
	})
}

func Quit() {
	systray.Quit()
}

func selectMode(mode config.Mode, change func(config.Mode)) {
	go change(mode)
}

func syncChecked(mode config.Mode, work, coding, gaming *systray.MenuItem) {
	work.Uncheck()
	coding.Uncheck()
	gaming.Uncheck()
	switch mode {
	case config.Work:
		work.Check()
	case config.Coding:
		coding.Check()
	case config.Gaming:
		gaming.Check()
	}
}

func title(mode config.Mode) string {
	switch mode {
	case config.Work:
		return "Work"
	case config.Coding:
		return "Coding"
	case config.Gaming:
		return "Gaming"
	default:
		return "Work"
	}
}

func clock(elapsed time.Duration) string {
	if elapsed < 0 {
		elapsed = 0
	}
	total := int(elapsed.Seconds())
	return fmt.Sprintf("%02d:%02d:%02d", total/3600, total%3600/60, total%60)
}

func icon() []byte {
	var data bytes.Buffer
	binary.Write(&data, binary.LittleEndian, uint16(0))
	binary.Write(&data, binary.LittleEndian, uint16(1))
	binary.Write(&data, binary.LittleEndian, uint16(1))
	data.Write([]byte{1, 1, 0, 0, 1, 0, 32, 0})
	binary.Write(&data, binary.LittleEndian, uint32(48))
	binary.Write(&data, binary.LittleEndian, uint32(22))
	binary.Write(&data, binary.LittleEndian, uint32(40))
	binary.Write(&data, binary.LittleEndian, int32(1))
	binary.Write(&data, binary.LittleEndian, int32(2))
	binary.Write(&data, binary.LittleEndian, uint16(1))
	binary.Write(&data, binary.LittleEndian, uint16(32))
	binary.Write(&data, binary.LittleEndian, uint32(0))
	binary.Write(&data, binary.LittleEndian, uint32(4))
	binary.Write(&data, binary.LittleEndian, int32(0))
	binary.Write(&data, binary.LittleEndian, int32(0))
	binary.Write(&data, binary.LittleEndian, uint32(0))
	binary.Write(&data, binary.LittleEndian, uint32(0))
	data.Write([]byte{75, 135, 220, 255})
	data.Write([]byte{0, 0, 0, 0})
	return data.Bytes()
}
