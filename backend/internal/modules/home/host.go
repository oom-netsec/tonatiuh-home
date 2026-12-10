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

// Host reads the health of the machine Tonatiuh runs on from the kernel's files (mounted read-only), on any Linux.
// On a Raspberry Pi also the voltage and the firmware throttling, without vcgencmd or privileges.
type Host struct {
	Root string // "/" or wherever the host's system is mounted
	Disk string // which file system is measured
}

const maxHost = 4 << 10 // the host's os-release: under 1 KB

// Read reads the host's health.
func (h *Host) Read(context.Context, reading.Orders) (any, error) {
	var d reading.HostData
	temp, err := h.number("sys/class/thermal/thermal_zone0/temp")
	if err != nil { // without thermal_zone, the CPU's hwmon (that is how a Pi looks inside the container)
		temp, err = h.number(filepath.Join(h.hwmon("cpu_thermal"), "temp1_input"))
	}
	if err == nil { // some machines (and VMs) have no sensor: unknown, not zero
		d.Temperature = new(round(temp/1000, 1))
	}
	// A Pi is recognized by the rpi_volt hwmon (new kernels) or by get_throttled (old ones). /proc/device-tree and /sys/firmware are
	// hidden in the container: the model doesn't count.
	volt := h.hwmon("rpi_volt")
	_, errG := os.Stat(filepath.Join(h.Root, "sys/devices/platform/soc/soc:firmware/get_throttled"))
	d.IsRaspberry = volt != "" || errG == nil
	// get_throttled: bits 0 undervoltage now, 2 throttled now, 16 and 18 since boot. Unreadable or no file: unknown.
	if g, err := h.text("sys/devices/platform/soc/soc:firmware/get_throttled"); err == nil {
		if n, err := strconv.ParseUint(strings.TrimPrefix(strings.TrimSpace(g), "0x"), 16, 32); err == nil {
			d.Undervoltage, d.Throttled, d.UndervoltageSinceBoot, d.ThrottledSinceBoot = new(n&1 != 0), new(n&(1<<2) != 0), new(n&(1<<16) != 0), new(n&(1<<18) != 0)
		}
	}
	// rpi_volt: the current undervoltage alarm; it wins over get_throttled. Throttling and history only from get_throttled: they aren't made up.
	if volt != "" {
		if a, err := h.text(filepath.Join(volt, "in0_lcrit_alarm")); err == nil {
			if x := strings.TrimSpace(a); x == "0" || x == "1" {
				d.Undervoltage = new(x == "1")
			}
		}
	}
	var s syscall.Statfs_t
	if err := syscall.Statfs(h.Disk, &s); err != nil {
		return nil, fmt.Errorf("host: disk: %w", err)
	}
	if usable := s.Blocks - s.Bfree + s.Bavail; usable > 0 { // like df: the reserved part doesn't count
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

// version of this machine: the kernel always; the system only if Release lets the host's os-release be read (the container's isn't its own).
func (h *Host) version() []reading.Version {
	v := reading.Version{Source: reading.FromSystem, Read: time.Now().UTC()}
	if k, err := h.text("proc/sys/kernel/osrelease"); err == nil {
		v.Version = reading.FromDevice(k)
	}
	if d, err := h.text("host/os-release"); err == nil && len(d) <= maxHost {
		for l := range strings.Lines(d) {
			if x, es := strings.CutPrefix(strings.TrimSpace(l), "PRETTY_NAME="); es {
				v.SO = reading.FromDevice(strings.Trim(x, `"'`))
			}
		}
	}
	if v.Empty() {
		return nil
	}
	return []reading.Version{v}
}

// hwmon: the folder (relative to Root) of the sensor with that name, looked up by name and never by its number; empty if there is none.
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
		return 0, fmt.Errorf("host: %s is empty", rpath)
	}
	return strconv.ParseFloat(f[0], 64)
}

func round(v float64, n int) float64 {
	p := math.Pow10(n)
	return math.Round(v*p) / p
}
