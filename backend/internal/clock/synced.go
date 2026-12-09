package clock

import "syscall"

const (
	noSync   = 0x40 // STA_UNSYNC
	badClock = 5    // TIME_ERROR
)

// Sincronizado: el sistema dice que su hora sale de la red. Si no lo quiere decir, no se cree.
func Synced() bool {
	var t syscall.Timex
	state, err := syscall.Adjtimex(&t) // sin modos: solo lee
	return err == nil && state != badClock && t.Status&noSync == 0
}
