package casa

import (
	"os"
	"path/filepath"
	"testing"

	"tonatiuh/backend/internal/lectura"
)

// arbolHost arma un /sys y /proc falsos; pi dice si es una Raspberry.
func arbolHost(t *testing.T, pi bool) (string, func(r, v string)) {
	d := t.TempDir()
	pon := func(r, v string) {
		os.MkdirAll(filepath.Dir(filepath.Join(d, r)), 0o755)
		os.WriteFile(filepath.Join(d, r), []byte(v), 0o644)
	}
	pon("sys/class/thermal/thermal_zone0/temp", "51540\n")
	pon("proc/meminfo", "MemTotal: 4000 kB\nMemFree: 1 kB\nMemAvailable: 1000 kB\n")
	pon("proc/loadavg", "0.42 0.1 0.1 1/1 1\n")
	pon("proc/uptime", "7200.0 1\n")
	pon("proc/sys/kernel/osrelease", "6.6.0-ejemplo\n")
	if pi {
		pon("proc/device-tree/model", "Raspberry Pi 5 Model B Rev 1.0\x00")
	}
	return d, pon
}

func leerHost(t *testing.T, h *Host) lectura.DatosHost {
	t.Helper()
	x, err := h.Leer(ctx, lectura.Ordenes{})
	if err != nil {
		t.Fatal(err)
	}
	return x.(lectura.DatosHost)
}

func TestHostNoPi(t *testing.T) {
	d, pon := arbolHost(t, false) // ni model ni get_throttled: no es una Pi
	r := leerHost(t, &Host{Raiz: d, Disco: d})
	if r.EsRaspberry || r.BajoVoltaje != nil || r.Frenada != nil || r.BajoVoltajeArr != nil || r.FrenadaArr != nil {
		t.Fatalf("fuera de una Pi no hay voltaje ni freno: %+v", r)
	}
	if r.Temperatura == nil || *r.Temperatura != 51.5 || r.RAMPct != 75 || r.Carga != .42 || r.EncendidoH != 2 || r.DiscoPct <= 0 || r.DiscoLibreGb <= 0 {
		t.Fatalf("%+v", r)
	}
	if len(r.Versiones) != 1 || r.Versiones[0].Version != "6.6.0-ejemplo" || r.Versiones[0].SO != "" {
		t.Error("el os-release del contenedor no es el del host", r.Versiones)
	}
	pon("anfitrion/os-release", "NAME=x\nPRETTY_NAME=\"Sistema Ejemplo 13\"\n")
	if r := leerHost(t, &Host{Raiz: d, Disco: d}); r.Versiones[0].SO != "Sistema Ejemplo 13" || r.Versiones[0].Fuente != "sistema" {
		t.Error(r.Versiones)
	}
	os.Remove(filepath.Join(d, "sys/class/thermal/thermal_zone0/temp"))
	if r := leerHost(t, &Host{Raiz: d, Disco: d}); r.Temperatura != nil {
		t.Error("sin sensor la temperatura no se sabe, no es cero", *r.Temperatura)
	}
}

// rpiVolt pone el hwmon de la alarma de bajo voltaje (solo existe en una Raspberry Pi) con un número N cualquiera, y otro que no lo es.
func rpiVolt(pon func(r, v string), alarma string) {
	pon("sys/class/hwmon/hwmon0/name", "cpu_thermal\n")
	pon("sys/class/hwmon/hwmon0/temp1_input", "48000\n")
	pon("sys/class/hwmon/hwmon7/name", "rpi_volt\n")
	pon("sys/class/hwmon/hwmon7/in0_lcrit_alarm", alarma)
}

// Kernel nuevo (sin get_throttled): la Pi se reconoce por el hwmon rpi_volt, buscado por su nombre; solo se sabe la alarma de ahora.
func TestPiSoloRpiVolt(t *testing.T) {
	d, pon := arbolHost(t, false)
	rpiVolt(pon, "0\n")
	h := &Host{Raiz: d, Disco: d}
	r := leerHost(t, h)
	if !r.EsRaspberry || r.BajoVoltaje == nil || *r.BajoVoltaje {
		t.Fatalf("es una Pi, sin bajo voltaje ahora: %+v", r)
	}
	if r.BajoVoltajeArr != nil || r.Frenada != nil || r.FrenadaArr != nil {
		t.Fatalf("el freno y la historia no se inventan: %+v", r)
	}
	rpiVolt(pon, "1\n")
	if r := leerHost(t, h); r.BajoVoltaje == nil || !*r.BajoVoltaje {
		t.Fatalf("alarma en 1: bajo voltaje ahora: %+v", r)
	}
	rpiVolt(pon, "zz")
	if r := leerHost(t, h); !r.EsRaspberry || r.BajoVoltaje != nil {
		t.Fatalf("alarma ilegible: es Pi, voltaje no se sabe: %+v", r)
	}
}

// Kernel viejo: get_throttled da todo (ahora y desde el arranque).
func TestPiSoloGetThrottled(t *testing.T) {
	d, pon := arbolHost(t, false)
	pon("sys/devices/platform/soc/soc:firmware/get_throttled", "50005\n")
	h := &Host{Raiz: d, Disco: d}
	r := leerHost(t, h)
	if !r.EsRaspberry || r.BajoVoltaje == nil || !*r.BajoVoltaje || !*r.Frenada || !*r.BajoVoltajeArr || !*r.FrenadaArr {
		t.Fatalf("%+v", r)
	}
	pon("sys/devices/platform/soc/soc:firmware/get_throttled", "0x0\n")
	if r := leerHost(t, h); r.BajoVoltaje == nil || *r.BajoVoltaje || *r.FrenadaArr {
		t.Fatalf("%+v", r)
	}
	pon("sys/devices/platform/soc/soc:firmware/get_throttled", "zz")
	if r := leerHost(t, h); !r.EsRaspberry || r.BajoVoltaje != nil || r.Frenada != nil {
		t.Fatalf("ilegible es «no se sabe», no sana: %+v", r)
	}
}

// Con los dos, el bajo voltaje de ahora es el de la alarma; el freno y la historia, de get_throttled.
func TestPiConLosDos(t *testing.T) {
	d, pon := arbolHost(t, false)
	rpiVolt(pon, "1\n")
	pon("sys/devices/platform/soc/soc:firmware/get_throttled", "0x0\n")
	if r := leerHost(t, &Host{Raiz: d, Disco: d}); r.BajoVoltaje == nil || !*r.BajoVoltaje || r.FrenadaArr == nil || *r.FrenadaArr {
		t.Fatalf("%+v", r)
	}
}

// El modelo (/proc/device-tree) está oculto en el contenedor: no cuenta. Sin rpi_volt ni get_throttled, no es una Pi.
func TestPiNinguno(t *testing.T) {
	d, _ := arbolHost(t, true)
	if r := leerHost(t, &Host{Raiz: d, Disco: d}); r.EsRaspberry || r.BajoVoltaje != nil {
		t.Fatalf("%+v", r)
	}
}

// Sin thermal_zone, la temperatura sale del hwmon cpu_thermal.
func TestTemperaturaPorHwmon(t *testing.T) {
	d, pon := arbolHost(t, false)
	os.Remove(filepath.Join(d, "sys/class/thermal/thermal_zone0/temp"))
	rpiVolt(pon, "0\n")
	if r := leerHost(t, &Host{Raiz: d, Disco: d}); r.Temperatura == nil || *r.Temperatura != 48 {
		t.Fatalf("%+v", r)
	}
}
