package clock

import "syscall"

const (
	noSync   = 0x40 // STA_UNSYNC
	badClock = 5    // TIME_ERROR
)

// Synced reports whether the system says its time comes from the network. If it will not say, it is not believed.
func Synced() bool {
	var t syscall.Timex
	state, err := syscall.Adjtimex(&t) // no modes: read only
	return err == nil && state != badClock && t.Status&noSync == 0
}
