//go:build !windows

package tray

func Run(actions Actions, ready chan<- struct{}) {
	close(ready)
	actions.Quit()
}

func Quit() {}
