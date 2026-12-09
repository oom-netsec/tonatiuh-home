package home

import (
	"os"
	"path/filepath"
	"testing"

	"tonatiuh/backend/internal/reading"
)

// arbolHost arma un /sys y /proc falsos; pi dice si es una Raspberry.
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
	d, set := hostTree(t, false) // ni model ni get_throttled: no es una Pi
	r := readHost(t, &Host{Root: d, Disk: d})
	if r.IsRaspberry || r.Undervoltage != nil || r.Throttled != nil || r.UndervoltageSinceBoot != nil || r.ThrottledSinceBoot != nil {
		t.Fatalf("fuera de una Pi no hay voltaje ni freno: %+v", r)
	}
	if r.Temperature == nil || *r.Temperature != 51.5 || r.RAMPct != 75 || r.Load != .42 || r.OnH != 2 || r.DiskPct <= 0 || r.FreeDiskGb <= 0 {
		t.Fatalf("%+v", r)
	}
	if len(r.Versions) != 1 || r.Versions[0].Version != "6.6.0-ejemplo" || r.Versions[0].OS != "" {
		t.Error("el os-release del contenedor no es el del host", r.Versions)
	}
	set("anfitrion/os-release", "NAME=x\nPRETTY_NAME=\"Sistema Ejemplo 13\"\n")
	if r := readHost(t, &Host{Root: d, Disk: d}); r.Versions[0].OS != "Sistema Ejemplo 13" || r.Versions[0].Source != "sistema" {
		t.Error(r.Versions)
	}
	os.Remove(filepath.Join(d, "sys/class/thermal/thermal_zone0/temp"))
	if r := readHost(t, &Host{Root: d, Disk: d}); r.Temperature != nil {
		t.Error("sin sensor la temperatura no se sabe, no es cero", *r.Temperature)
	}
}

// rpiVolt pone el hwmon de la alarma de bajo voltaje (solo existe en una Raspberry Pi) con un número N cualquiera, y otro que no lo es.
func rpiVolt(set func(r, v string), alarm string) {
	set("sys/class/hwmon/hwmon0/name", "cpu_thermal\n")
	set("sys/class/hwmon/hwmon0/temp1_input", "48000\n")
	set("sys/class/hwmon/hwmon7/name", "rpi_volt\n")
	set("sys/class/hwmon/hwmon7/in0_lcrit_alarm", alarm)
}

// Kernel nuevo (sin get_throttled): la Pi se reconoce por el hwmon rpi_volt, buscado por su nombre; solo se sabe la alarma de ahora.
func TestPiOnlyRpiVolt(t *testing.T) {
	d, set := hostTree(t, false)
	rpiVolt(set, "0\n")
	h := &Host{Root: d, Disk: d}
	r := readHost(t, h)
	if !r.IsRaspberry || r.Undervoltage == nil || *r.Undervoltage {
		t.Fatalf("es una Pi, sin bajo voltaje ahora: %+v", r)
	}
	if r.UndervoltageSinceBoot != nil || r.Throttled != nil || r.ThrottledSinceBoot != nil {
		t.Fatalf("el freno y la historia no se inventan: %+v", r)
	}
	rpiVolt(set, "1\n")
	if r := readHost(t, h); r.Undervoltage == nil || !*r.Undervoltage {
		t.Fatalf("alarma en 1: bajo voltaje ahora: %+v", r)
	}
	rpiVolt(set, "zz")
	if r := readHost(t, h); !r.IsRaspberry || r.Undervoltage != nil {
		t.Fatalf("alarma ilegible: es Pi, voltaje no se sabe: %+v", r)
	}
}

// Kernel viejo: get_throttled da todo (ahora y desde el arranque).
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
		t.Fatalf("ilegible es «no se sabe», no sana: %+v", r)
	}
}

// Con los dos, el bajo voltaje de ahora es el de la alarma; el freno y la historia, de get_throttled.
func TestPiWithTwo(t *testing.T) {
	d, set := hostTree(t, false)
	rpiVolt(set, "1\n")
	set("sys/devices/platform/soc/soc:firmware/get_throttled", "0x0\n")
	if r := readHost(t, &Host{Root: d, Disk: d}); r.Undervoltage == nil || !*r.Undervoltage || r.ThrottledSinceBoot == nil || *r.ThrottledSinceBoot {
		t.Fatalf("%+v", r)
	}
}

// El modelo (/proc/device-tree) está oculto en el contenedor: no cuenta. Sin rpi_volt ni get_throttled, no es una Pi.
func TestPiNone(t *testing.T) {
	d, _ := hostTree(t, true)
	if r := readHost(t, &Host{Root: d, Disk: d}); r.IsRaspberry || r.Undervoltage != nil {
		t.Fatalf("%+v", r)
	}
}

// Sin thermal_zone, la temperatura sale del hwmon cpu_thermal.
func TestTemperatureByHwmon(t *testing.T) {
	d, set := hostTree(t, false)
	os.Remove(filepath.Join(d, "sys/class/thermal/thermal_zone0/temp"))
	rpiVolt(set, "0\n")
	if r := readHost(t, &Host{Root: d, Disk: d}); r.Temperature == nil || *r.Temperature != 48 {
		t.Fatalf("%+v", r)
	}
}
