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

func TestHostPi(t *testing.T) {
	d, pon := arbolHost(t, true)
	h := &Host{Raiz: d, Disco: d}
	if r := leerHost(t, h); !r.EsRaspberry || r.BajoVoltaje != nil || r.Frenada != nil {
		t.Fatalf("Pi sin get_throttled: no se sabe, %+v", r)
	}
	pon("sys/devices/platform/soc/soc:firmware/get_throttled", "50005\n")
	r := leerHost(t, h)
	if !r.EsRaspberry || r.BajoVoltaje == nil || !*r.BajoVoltaje || !*r.Frenada || !*r.BajoVoltajeArr || !*r.FrenadaArr {
		t.Fatalf("%+v", r)
	}
	pon("sys/devices/platform/soc/soc:firmware/get_throttled", "0x0\n")
	if r := leerHost(t, h); r.BajoVoltaje == nil || *r.BajoVoltaje || *r.FrenadaArr {
		t.Fatalf("%+v", r)
	}
	pon("sys/devices/platform/soc/soc:firmware/get_throttled", "zz")
	if r := leerHost(t, h); r.BajoVoltaje != nil || r.Frenada != nil {
		t.Fatalf("ilegible es «no se sabe», no sana: %+v", r)
	}
}

// En el contenedor, Docker oculta /sys/firmware (y con él /proc/device-tree/model): la Pi se reconoce por get_throttled, que sí se ve.
func TestPiSoloPorGetThrottled(t *testing.T) {
	d, pon := arbolHost(t, false) // sin model, como dentro del contenedor
	pon("sys/devices/platform/soc/soc:firmware/get_throttled", "50005\n")
	r := leerHost(t, &Host{Raiz: d, Disco: d})
	if !r.EsRaspberry || r.BajoVoltaje == nil || !*r.BajoVoltaje || r.Frenada == nil || !*r.Frenada {
		t.Fatalf("solo get_throttled: es una Pi, con voltaje y freno: %+v", r)
	}
}

// Con model y sin get_throttled (el firmware no lo publica): es una Pi, y el voltaje no se sabe.
func TestPiPorModelSinVoltaje(t *testing.T) {
	d, _ := arbolHost(t, true)
	if r := leerHost(t, &Host{Raiz: d, Disco: d}); !r.EsRaspberry || r.BajoVoltaje != nil || r.Frenada != nil {
		t.Fatalf("%+v", r)
	}
}
