package casa

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"tonatiuh/backend/internal/lectura"
)

// Host lee la salud de la máquina donde corre Tonatiuh de los archivos del kernel (montados de solo lectura), en cualquier Linux.
// En una Raspberry Pi también el voltaje y el freno del firmware, sin vcgencmd ni privilegios.
type Host struct {
	Raiz  string // "/" o donde esté montado el sistema del host
	Disco string // qué sistema de archivos se mide
}

const maxHost = 4 << 10 // os-release del anfitrión: pesa menos de 1 KB

// Leer.
func (h *Host) Leer(context.Context, lectura.Ordenes) (any, error) {
	var d lectura.DatosHost
	temp, err := h.numero("sys/class/thermal/thermal_zone0/temp")
	if err != nil { // sin thermal_zone, el hwmon del CPU (así se ve en una Pi dentro del contenedor)
		temp, err = h.numero(filepath.Join(h.hwmon("cpu_thermal"), "temp1_input"))
	}
	if err == nil { // hay máquinas (y VMs) sin sensor: no se sabe, no es cero
		d.Temperatura = new(redondo(temp/1000, 1))
	}
	// Una Pi se reconoce por el hwmon rpi_volt (kernels nuevos) o por get_throttled (viejos). /proc/device-tree y /sys/firmware están
	// ocultos en el contenedor: el modelo no cuenta.
	volt := h.hwmon("rpi_volt")
	_, errG := os.Stat(filepath.Join(h.Raiz, "sys/devices/platform/soc/soc:firmware/get_throttled"))
	d.EsRaspberry = volt != "" || errG == nil
	// get_throttled: bits 0 bajo voltaje ahora, 2 frenada ahora, 16 y 18 desde el arranque. Ilegible o sin el archivo: no se sabe.
	if g, err := h.texto("sys/devices/platform/soc/soc:firmware/get_throttled"); err == nil {
		if n, err := strconv.ParseUint(strings.TrimPrefix(strings.TrimSpace(g), "0x"), 16, 32); err == nil {
			d.BajoVoltaje, d.Frenada, d.BajoVoltajeArr, d.FrenadaArr = new(n&1 != 0), new(n&(1<<2) != 0), new(n&(1<<16) != 0), new(n&(1<<18) != 0)
		}
	}
	// rpi_volt: la alarma de bajo voltaje de ahora; gana sobre get_throttled. El freno y la historia, solo de get_throttled: no se inventan.
	if volt != "" {
		if a, err := h.texto(filepath.Join(volt, "in0_lcrit_alarm")); err == nil {
			if x := strings.TrimSpace(a); x == "0" || x == "1" {
				d.BajoVoltaje = new(x == "1")
			}
		}
	}
	var s syscall.Statfs_t
	if err := syscall.Statfs(h.Disco, &s); err != nil {
		return nil, fmt.Errorf("host: disco: %w", err)
	}
	if usable := s.Blocks - s.Bfree + s.Bavail; usable > 0 { // como df: lo reservado no cuenta
		d.DiscoLibreGb = redondo(float64(s.Bavail)*float64(s.Bsize)/(1<<30), 1)
		d.DiscoPct = math.Ceil(float64(s.Blocks-s.Bfree) * 100 / float64(usable))
	}
	m, err := h.texto("proc/meminfo")
	if err != nil {
		return nil, err
	}
	mem := map[string]float64{}
	for l := bufio.NewScanner(bytes.NewReader([]byte(m))); l.Scan(); {
		if f := strings.Fields(l.Text()); len(f) >= 2 {
			mem[f[0]], _ = strconv.ParseFloat(f[1], 64)
		}
	}
	if total := mem["MemTotal:"]; total > 0 {
		d.RAMPct = math.Round((total - mem["MemAvailable:"]) * 100 / total)
	}
	if d.Carga, err = h.numero("proc/loadavg"); err != nil {
		return nil, err
	}
	u, err := h.numero("proc/uptime")
	d.EncendidoH = redondo(u/3600, 1)
	d.Versiones = h.version()
	return d, err
}

// version de esta máquina: el kernel siempre; el sistema solo si Release deja leer el os-release del anfitrión (el del contenedor no es el suyo).
func (h *Host) version() []lectura.Version {
	v := lectura.Version{Fuente: lectura.DelSistema, Leido: time.Now().UTC()}
	if k, err := h.texto("proc/sys/kernel/osrelease"); err == nil {
		v.Version = lectura.DeEquipo(k)
	}
	if d, err := h.texto("anfitrion/os-release"); err == nil && len(d) <= maxHost {
		for l := range strings.Lines(d) {
			if x, es := strings.CutPrefix(strings.TrimSpace(l), "PRETTY_NAME="); es {
				v.SO = lectura.DeEquipo(strings.Trim(x, `"'`))
			}
		}
	}
	if v.Vacia() {
		return nil
	}
	return []lectura.Version{v}
}

// hwmon: la carpeta (relativa a Raiz) del sensor con ese nombre, buscado por name y nunca por su número; vacía si no hay.
func (h *Host) hwmon(nombre string) string {
	l, _ := filepath.Glob(filepath.Join(h.Raiz, "sys/class/hwmon/hwmon*/name"))
	for _, n := range l {
		if b, err := os.ReadFile(n); err == nil && strings.TrimSpace(string(b)) == nombre {
			r, _ := filepath.Rel(h.Raiz, filepath.Dir(n))
			return r
		}
	}
	return ""
}

func (h *Host) texto(ruta string) (string, error) {
	b, err := os.ReadFile(filepath.Join(h.Raiz, ruta))
	return string(b), err
}

func (h *Host) numero(ruta string) (float64, error) {
	t, err := h.texto(ruta)
	if err != nil {
		return 0, err
	}
	f := strings.Fields(t)
	if len(f) == 0 {
		return 0, fmt.Errorf("host: %s vacío", ruta)
	}
	return strconv.ParseFloat(f[0], 64)
}

func redondo(v float64, n int) float64 {
	p := math.Pow10(n)
	return math.Round(v*p) / p
}
