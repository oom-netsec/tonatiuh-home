package home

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

	"tonatiuh/backend/internal/reading"
)

// Host lee la salud de la máquina donde corre Tonatiuh de los archivos del kernel (montados de solo lectura), en cualquier Linux.
// En una Raspberry Pi también el voltaje y el freno del firmware, sin vcgencmd ni privilegios.
type Host struct {
	Root string // "/" o donde esté montado el sistema del host
	Disk string // qué sistema de archivos se mide
}

const maxHost = 4 << 10 // os-release del anfitrión: pesa menos de 1 KB

// Leer.
func (h *Host) Read(context.Context, reading.Orders) (any, error) {
	var d reading.HostData
	temp, err := h.number("sys/class/thermal/thermal_zone0/temp")
	if err != nil { // sin thermal_zone, el hwmon del CPU (así se ve en una Pi dentro del contenedor)
		temp, err = h.number(filepath.Join(h.hwmon("cpu_thermal"), "temp1_input"))
	}
	if err == nil { // hay máquinas (y VMs) sin sensor: no se sabe, no es cero
		d.Temperature = new(round(temp/1000, 1))
	}
	// Una Pi se reconoce por el hwmon rpi_volt (kernels nuevos) o por get_throttled (viejos). /proc/device-tree y /sys/firmware están
	// ocultos en el contenedor: el modelo no cuenta.
	volt := h.hwmon("rpi_volt")
	_, errG := os.Stat(filepath.Join(h.Root, "sys/devices/platform/soc/soc:firmware/get_throttled"))
	d.IsRaspberry = volt != "" || errG == nil
	// get_throttled: bits 0 bajo voltaje ahora, 2 frenada ahora, 16 y 18 desde el arranque. Ilegible o sin el archivo: no se sabe.
	if g, err := h.text("sys/devices/platform/soc/soc:firmware/get_throttled"); err == nil {
		if n, err := strconv.ParseUint(strings.TrimPrefix(strings.TrimSpace(g), "0x"), 16, 32); err == nil {
			d.Undervoltage, d.Throttled, d.UndervoltageSinceBoot, d.ThrottledSinceBoot = new(n&1 != 0), new(n&(1<<2) != 0), new(n&(1<<16) != 0), new(n&(1<<18) != 0)
		}
	}
	// rpi_volt: la alarma de bajo voltaje de ahora; gana sobre get_throttled. El freno y la historia, solo de get_throttled: no se inventan.
	if volt != "" {
		if a, err := h.text(filepath.Join(volt, "in0_lcrit_alarm")); err == nil {
			if x := strings.TrimSpace(a); x == "0" || x == "1" {
				d.Undervoltage = new(x == "1")
			}
		}
	}
	var s syscall.Statfs_t
	if err := syscall.Statfs(h.Disk, &s); err != nil {
		return nil, fmt.Errorf("host: disco: %w", err)
	}
	if usable := s.Blocks - s.Bfree + s.Bavail; usable > 0 { // como df: lo reservado no cuenta
		d.FreeDiskGb = round(float64(s.Bavail)*float64(s.Bsize)/(1<<30), 1)
		d.DiskPct = math.Ceil(float64(s.Blocks-s.Bfree) * 100 / float64(usable))
	}
	m, err := h.text("proc/meminfo")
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
	if d.Load, err = h.number("proc/loadavg"); err != nil {
		return nil, err
	}
	u, err := h.number("proc/uptime")
	d.OnH = round(u/3600, 1)
	d.Versions = h.version()
	return d, err
}

// version de esta máquina: el kernel siempre; el sistema solo si Release deja leer el os-release del anfitrión (el del contenedor no es el suyo).
func (h *Host) version() []reading.Version {
	v := reading.Version{Source: reading.FromSystem, Read: time.Now().UTC()}
	if k, err := h.text("proc/sys/kernel/osrelease"); err == nil {
		v.Version = reading.FromDevice(k)
	}
	if d, err := h.text("anfitrion/os-release"); err == nil && len(d) <= maxHost {
		for l := range strings.Lines(d) {
			if x, is := strings.CutPrefix(strings.TrimSpace(l), "PRETTY_NAME="); is {
				v.OS = reading.FromDevice(strings.Trim(x, `"'`))
			}
		}
	}
	if v.Empty() {
		return nil
	}
	return []reading.Version{v}
}

// hwmon: la carpeta (relativa a Raiz) del sensor con ese nombre, buscado por name y nunca por su número; vacía si no hay.
func (h *Host) hwmon(name string) string {
	l, _ := filepath.Glob(filepath.Join(h.Root, "sys/class/hwmon/hwmon*/name"))
	for _, n := range l {
		if b, err := os.ReadFile(n); err == nil && strings.TrimSpace(string(b)) == name {
			r, _ := filepath.Rel(h.Root, filepath.Dir(n))
			return r
		}
	}
	return ""
}

func (h *Host) text(rpath string) (string, error) {
	b, err := os.ReadFile(filepath.Join(h.Root, rpath))
	return string(b), err
}

func (h *Host) number(rpath string) (float64, error) {
	t, err := h.text(rpath)
	if err != nil {
		return 0, err
	}
	f := strings.Fields(t)
	if len(f) == 0 {
		return 0, fmt.Errorf("host: %s vacío", rpath)
	}
	return strconv.ParseFloat(f[0], 64)
}

func round(v float64, n int) float64 {
	p := math.Pow10(n)
	return math.Round(v*p) / p
}
