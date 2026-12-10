package home

import (
	"os"
	"path/filepath"
	"testing"

	"tonatiuh/backend/internal/reading"
)

// hostTree builds a fake /sys and /proc; pi says whether it is a Raspberry.
func hostTree(t *testing.T, pi bool) (string, func(r, v string)) {
	d := t.TempDir()
	set := func(r, v string) {
		os.MkdirAll(filepath.Dir(filepath.Join(d, r)), 0o755)
		os.WriteFile(filepath.Join(d, r), []byte(v), 0o644)
	}
	set("sys/class/thermal/thermal_zone0/temp", "51540\n")
	set("proc/meminfo", "MemTotal: 4000 kB\nMemFree: 1 kB\nMemAvailable: 1000 kB\n")
	set("proc/loadavg", "0.42 0.1 0.1 1/1 1\n")
	set("proc/uptime", "7200.0 1\n")
	set("proc/sys/kernel/osrelease", "6.6.0-ejemplo\n")
	if pi {
		set("proc/device-tree/model", "Raspberry Pi 5 Model B Rev 1.0\x00")
	}
	return d, set
}

func readHost(t *testing.T, h *Host) reading.HostData {
	t.Helper()
	x, err := h.Read(ctx, reading.Orders{})
	if err != nil {
		t.Fatal(err)
	}
	return x.(reading.HostData)
}

func TestHostNotPi(t *testing.T) {
	d, set := hostTree(t, false) // neither model nor get_throttled: not a Pi
	r := readHost(t, &Host{Root: d, Disk: d})
	if r.IsRaspberry || r.Undervoltage != nil || r.Throttled != nil || r.UndervoltageSinceBoot != nil || r.ThrottledSinceBoot != nil {
		t.Fatalf("off a Pi there is no voltage or throttling: %+v", r)
	}
	if r.Temperature == nil || *r.Temperature != 51.5 || r.RAMPct != 75 || r.Load != .42 || r.OnH != 2 || r.DiskPct <= 0 || r.FreeDiskGb <= 0 {
		t.Fatalf("%+v", r)
	}
	if len(r.Versions) != 1 || r.Versions[0].Version != "6.6.0-ejemplo" || r.Versions[0].SO != "" {
		t.Error("the container's os-release is not the host's", r.Versions)
	}
	set("host/os-release", "NAME=x\nPRETTY_NAME=\"Sistema Ejemplo 13\"\n")
	if r := readHost(t, &Host{Root: d, Disk: d}); r.Versions[0].SO != "Sistema Ejemplo 13" || r.Versions[0].Source != "system" {
		t.Error(r.Versions)
	}
	os.Remove(filepath.Join(d, "sys/class/thermal/thermal_zone0/temp"))
	if r := readHost(t, &Host{Root: d, Disk: d}); r.Temperature != nil {
		t.Error("without a sensor the temperature is unknown, not zero", *r.Temperature)
	}
}

// rpiVolt sets the undervoltage alarm hwmon (it only exists on a Raspberry Pi) under an arbitrary number N, and another one that isn't it.
func rpiVolt(set func(r, v string), alarm string) {
	set("sys/class/hwmon/hwmon0/name", "cpu_thermal\n")
	set("sys/class/hwmon/hwmon0/temp1_input", "48000\n")
	set("sys/class/hwmon/hwmon7/name", "rpi_volt\n")
	set("sys/class/hwmon/hwmon7/in0_lcrit_alarm", alarm)
}

// New kernel (without get_throttled): the Pi is recognized by the rpi_volt hwmon, looked up by name; only the current alarm is known.
func TestPiOnlyRpiVolt(t *testing.T) {
	d, set := hostTree(t, false)
	rpiVolt(set, "0\n")
	h := &Host{Root: d, Disk: d}
	r := readHost(t, h)
	if !r.IsRaspberry || r.Undervoltage == nil || *r.Undervoltage {
		t.Fatalf("it is a Pi, without undervoltage now: %+v", r)
	}
	if r.UndervoltageSinceBoot != nil || r.Throttled != nil || r.ThrottledSinceBoot != nil {
		t.Fatalf("throttling and history aren't made up: %+v", r)
	}
	rpiVolt(set, "1\n")
	if r := readHost(t, h); r.Undervoltage == nil || !*r.Undervoltage {
		t.Fatalf("alarm at 1: undervoltage now: %+v", r)
	}
	rpiVolt(set, "zz")
	if r := readHost(t, h); !r.IsRaspberry || r.Undervoltage != nil {
		t.Fatalf("unreadable alarm: it is a Pi, voltage unknown: %+v", r)
	}
}

// Old kernel: get_throttled gives everything (now and since boot).
func TestPiOnlyGetThrottled(t *testing.T) {
	d, set := hostTree(t, false)
	set("sys/devices/platform/soc/soc:firmware/get_throttled", "50005\n")
	h := &Host{Root: d, Disk: d}
	r := readHost(t, h)
	if !r.IsRaspberry || r.Undervoltage == nil || !*r.Undervoltage || !*r.Throttled || !*r.UndervoltageSinceBoot || !*r.ThrottledSinceBoot {
		t.Fatalf("%+v", r)
	}
	set("sys/devices/platform/soc/soc:firmware/get_throttled", "0x0\n")
	if r := readHost(t, h); r.Undervoltage == nil || *r.Undervoltage || *r.ThrottledSinceBoot {
		t.Fatalf("%+v", r)
	}
	set("sys/devices/platform/soc/soc:firmware/get_throttled", "zz")
	if r := readHost(t, h); !r.IsRaspberry || r.Undervoltage != nil || r.Throttled != nil {
		t.Fatalf("unreadable is «unknown», not healthy: %+v", r)
	}
}

// With both, the current undervoltage is the alarm's; throttling and history come from get_throttled.
func TestPiWithTwo(t *testing.T) {
	d, set := hostTree(t, false)
	rpiVolt(set, "1\n")
	set("sys/devices/platform/soc/soc:firmware/get_throttled", "0x0\n")
	if r := readHost(t, &Host{Root: d, Disk: d}); r.Undervoltage == nil || !*r.Undervoltage || r.ThrottledSinceBoot == nil || *r.ThrottledSinceBoot {
		t.Fatalf("%+v", r)
	}
}

// The model (/proc/device-tree) is hidden in the container: it doesn't count. Without rpi_volt or get_throttled, it is not a Pi.
func TestPiNone(t *testing.T) {
	d, _ := hostTree(t, true)
	if r := readHost(t, &Host{Root: d, Disk: d}); r.IsRaspberry || r.Undervoltage != nil {
		t.Fatalf("%+v", r)
	}
}

// Without thermal_zone, the temperature comes from the cpu_thermal hwmon.
func TestTemperatureByHwmon(t *testing.T) {
	d, set := hostTree(t, false)
	os.Remove(filepath.Join(d, "sys/class/thermal/thermal_zone0/temp"))
	rpiVolt(set, "0\n")
	if r := readHost(t, &Host{Root: d, Disk: d}); r.Temperature == nil || *r.Temperature != 48 {
		t.Fatalf("%+v", r)
	}
}
