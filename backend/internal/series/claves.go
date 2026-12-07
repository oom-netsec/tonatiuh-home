package series

import (
	"math"
	"regexp"
	"strings"

	"tonatiuh/backend/internal/lectura"
)

// Clave describe una métrica: unidad, cuánto puede moverse sin que valga la pena otra fila, y cada cuánto llega como máximo.
// Quién la usa va en el comentario de cada renglón (ADR 0007).
type clase struct {
	patron   *regexp.Regexp
	unidad   string
	abs, rel float64 // tolerancia absoluta y relativa: vale la mayor
	huecoS   int64   // sin lectura en este tiempo, el tramo se corta
}

const huecoNormal = 150

// El nombre de un puerto (el que da el switch) y la clave de un switch que no es el principal.
const (
	nombrePuerto = `[A-Za-z0-9][A-Za-z0-9./:-]{0,31}`
	clave        = `[a-z][a-z0-9-]{0,23}`
)

// deOtroSwitch: «sw-<clave>.…» solo con una clave que puede ser de otro switch (ni switch ni ewc).
func deOtroSwitch(k string) bool {
	c, _, _ := strings.Cut(strings.TrimPrefix(k, "sw-"), ".")
	return !strings.HasPrefix(k, "sw-") || lectura.ClaveOtroSwitch(c)
}

var clases = []clase{
	{regexp.MustCompile(`^ap\.[^.]+\.clientes$`), "clientes", 0, 0, huecoNormal},                         // estadísticas (máximo del día), gráficas
	{regexp.MustCompile(`^ap\.[^.]+\.[0-9.]+\.uso_canal$`), "%", 2, 0, huecoNormal},                      // salud: canal_lleno
	{regexp.MustCompile(`^tplink\.medido$`), "0/1", 0, 0, HuecoTplink},                                   // Cuándo se midió el TP-Link (huecos de sus clientes en la ficha)
	{regexp.MustCompile(`^net\.(internet|modem|proveedor_falla)$`), "0/1", 0, 0, huecoNormal},            // Proveedor, incidentes
	{regexp.MustCompile(`^net\.latencia$`), "ms", 1, .1, huecoNormal},                                    // Proveedor, portada
	{regexp.MustCompile(`^net\.perdida$`), "%", 0, 0, huecoNormal},                                       // portada
	{regexp.MustCompile(`^net\.(bajada|subida)$`), "Mbit/s", 0, 0, 0},                                    // Proveedor: cada prueba es un punto
	{regexp.MustCompile(`^net\.consumo_(bajada|subida)$`), "bit/s", 1000, .1, huecoNormal},               // portada
	{regexp.MustCompile(`^sw\.temperatura$`), "°C", 0, 0, huecoNormal},                                   // gráficas del switch
	{regexp.MustCompile(`^sw\.cpu$`), "%", 2, 0, huecoNormal},                                            // gráficas del switch
	{regexp.MustCompile(`^sw\.poe_w$`), "W", 1, 0, huecoNormal},                                          // gráficas del switch
	{regexp.MustCompile(`^sw\.` + nombrePuerto + `\.poe_uso_w$`), "W", .3, 0, huecoNormal},               // energía y cálculo del UPS
	{regexp.MustCompile(`^sw-` + clave + `\.temperatura$`), "°C", 0, 0, huecoNormal},                     // los demás switches: igual que el principal
	{regexp.MustCompile(`^sw-` + clave + `\.cpu$`), "%", 2, 0, huecoNormal},                              //
	{regexp.MustCompile(`^sw-` + clave + `\.poe_w$`), "W", 1, 0, huecoNormal},                            //
	{regexp.MustCompile(`^sw-` + clave + `\.` + nombrePuerto + `\.poe_uso_w$`), "W", .3, 0, huecoNormal}, //
	{regexp.MustCompile(`^eq\.[0-9a-f-]+\.(latencia|perdida)$`), "ms o %", 1, .1, huecoNormal},           // equipos con «calidad»
	{regexp.MustCompile(`^net\.puerta\.(latencia|perdida)$`), "ms o %", 1, .1, huecoNormal},              // 0.2: la puerta de enlace, sin equipos que vigilar
	{regexp.MustCompile(`^pc\.[a-z0-9-]+\.(cpu|ram)$`), "%", 2, 0, 600},                                  // gráfica de 24 h de la computadora
	{regexp.MustCompile(`^host\.temperatura$`), "°C", 1, 0, huecoNormal},                                 // Operación → Host
	{regexp.MustCompile(`^host\.bajo_voltaje$`), "0/1", 0, 0, huecoNormal},                               // Operación → Host
}

// Salen de puertos_muestras y muestras, que ya se guardan: no ocupan nada más.
var (
	puertoTasa = regexp.MustCompile(`^sw(?:-(` + clave + `))?\.(` + nombrePuerto + `)\.(entrada|salida|descartes)$`)
	senalWiFi  = regexp.MustCompile(`^wifi\.((?:[0-9a-f]{2}:){5}[0-9a-f]{2})\.rssi$`)
)

func claseDe(clave string) (clase, bool) {
	if !deOtroSwitch(clave) {
		return clase{}, false
	}
	for _, c := range clases {
		if c.patron.MatchString(clave) {
			return c, true
		}
	}
	return clase{}, false
}

// Unidad de una clave; falso si la clave no existe.
func Unidad(clave string) (string, bool) {
	if m := puertoTasa.FindStringSubmatch(clave); m != nil && deOtroSwitch(clave) {
		if m[3] == "descartes" {
			return "paquetes/h", true
		}
		return "bit/s", true
	}
	if senalWiFi.MatchString(clave) {
		return "dBm", true
	}
	c, hay := claseDe(clave)
	if hay && c.unidad == "ms o %" {
		c.unidad = "ms"
		if strings.HasSuffix(clave, ".perdida") {
			c.unidad = "%"
		}
	}
	return c.unidad, hay
}

func (c clase) igual(a, b float64) bool {
	return math.Abs(a-b) <= math.Max(c.abs, c.rel*math.Abs(a))
}
