package tray

import (
	"bytes"
	"encoding/binary"
	"sync"

	"github.com/getlantern/systray"
	"github.com/samokhvalovvadym/StateFlow/internal/config"
)

func Run(requests chan config.Mode, quit func(), ready chan<- struct{}) {
	var readyOnce sync.Once
	signalReady := func() {
		readyOnce.Do(func() { close(ready) })
	}
	systray.Run(func() {
		systray.SetIcon(icon())
		systray.SetTitle("StateFlow")
		systray.SetTooltip("StateFlow - select a computer mode")

		work := systray.AddMenuItem("Work", "Work mode")
		coding := systray.AddMenuItem("Coding", "Coding mode")
		gaming := systray.AddMenuItem("Gaming", "Gaming mode")
		work.Check()
		systray.AddSeparator()
		exit := systray.AddMenuItem("Quit", "Exit StateFlow")
		signalReady()

		for {
			select {
			case <-work.ClickedCh:
				selectMode(config.Work, requests, work, coding, gaming)
			case <-coding.ClickedCh:
				selectMode(config.Coding, requests, work, coding, gaming)
			case <-gaming.ClickedCh:
				selectMode(config.Gaming, requests, work, coding, gaming)
			case <-exit.ClickedCh:
				quit()
				systray.Quit()
				return
			}
		}
	}, func() {
		quit()
		signalReady()
	})
}

func Quit() {
	systray.Quit()
}

func selectMode(mode config.Mode, requests chan config.Mode, work, coding, gaming *systray.MenuItem) {
	select {
	case requests <- mode:
	default:
		select {
		case <-requests:
		default:
		}
		requests <- mode
	}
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
