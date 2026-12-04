package reloj

import "syscall"

const (
	sinSincronizar = 0x40 // STA_UNSYNC
	malReloj       = 5    // TIME_ERROR
)

// Sincronizado: el sistema dice que su hora sale de la red. Si no lo quiere decir, no se cree.
func Sincronizado() bool {
	var t syscall.Timex
	estado, err := syscall.Adjtimex(&t) // sin modos: solo lee
	return err == nil && estado != malReloj && t.Status&sinSincronizar == 0
}
