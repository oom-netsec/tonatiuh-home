package series

import (
	"math"
	"regexp"
	"strings"

	"tonatiuh/backend/internal/reading"
)

// Clave describe una métrica: unidad, cuánto puede moverse sin que valga la pena otra fila, y cada cuánto llega como máximo.
// Quién la usa va en el comentario de cada renglón (ADR 0007).
type class struct {
	pattern  *regexp.Regexp
	unit     string
	abs, rel float64 // tolerancia absoluta y relativa: vale la mayor
	gapS     int64   // sin lectura en este tiempo, el tramo se corta
}

const normalGap = 150

// El nombre de un puerto (el que da el switch) y la clave de un switch que no es el principal.
const (
	portName = `[A-Za-z0-9][A-Za-z0-9./:-]{0,31}`
	keyName  = `[a-z][a-z0-9-]{0,23}`
)

// deOtroSwitch: «sw-<clave>.…» solo con una clave que puede ser de otro switch (ni switch ni ewc).
func fromOtherSwitch(k string) bool {
	c, _, _ := strings.Cut(strings.TrimPrefix(k, "sw-"), ".")
	return !strings.HasPrefix(k, "sw-") || reading.OtherSwitchKey(c)
}

var classes = []class{
	{regexp.MustCompile(`^ap\.[^.]+\.clients$`), "clients", 0, 0, normalGap},                          // estadísticas (máximo del día), gráficas
	{regexp.MustCompile(`^ap\.[^.]+\.[0-9.]+\.channel_utilization$`), "%", 2, 0, normalGap},           // salud: canal_lleno
	{regexp.MustCompile(`^tplink\.measured$`), "0/1", 0, 0, TplinkGap},                                // Cuándo se midió el TP-Link (huecos de sus clientes en la ficha)
	{regexp.MustCompile(`^net\.(internet|modem|provider_outage)$`), "0/1", 0, 0, normalGap},           // Proveedor, incidentes
	{regexp.MustCompile(`^net\.latency$`), "ms", 1, .1, normalGap},                                    // Proveedor, portada
	{regexp.MustCompile(`^net\.loss$`), "%", 0, 0, normalGap},                                         // portada
	{regexp.MustCompile(`^net\.(download|upload)$`), "Mbit/s", 0, 0, 0},                               // Proveedor: cada prueba es un punto
	{regexp.MustCompile(`^net\.usage_(download|upload)$`), "bit/s", 1000, .1, normalGap},              // portada
	{regexp.MustCompile(`^sw\.temperature$`), "°C", 0, 0, normalGap},                                  // gráficas del switch
	{regexp.MustCompile(`^sw\.cpu$`), "%", 2, 0, normalGap},                                           // gráficas del switch
	{regexp.MustCompile(`^sw\.poe_w$`), "W", 1, 0, normalGap},                                         // gráficas del switch
	{regexp.MustCompile(`^sw\.` + portName + `\.poe_used_w$`), "W", .3, 0, normalGap},                 // energía y cálculo del UPS
	{regexp.MustCompile(`^sw-` + keyName + `\.temperature$`), "°C", 0, 0, normalGap},                  // los demás switches: igual que el principal
	{regexp.MustCompile(`^sw-` + keyName + `\.cpu$`), "%", 2, 0, normalGap},                           //
	{regexp.MustCompile(`^sw-` + keyName + `\.poe_w$`), "W", 1, 0, normalGap},                         //
	{regexp.MustCompile(`^sw-` + keyName + `\.` + portName + `\.poe_used_w$`), "W", .3, 0, normalGap}, //
	{regexp.MustCompile(`^dev\.[0-9a-f-]+\.(latency|loss)$`), "ms o %", 1, .1, normalGap},             // equipos con «calidad»
	{regexp.MustCompile(`^net\.gateway\.(latency|loss)$`), "ms o %", 1, .1, normalGap},                // 0.2: la puerta de enlace, sin equipos que vigilar
	{regexp.MustCompile(`^pc\.[a-z0-9-]+\.(cpu|ram)$`), "%", 2, 0, 600},                               // gráfica de 24 h de la computadora
	{regexp.MustCompile(`^host\.temperature$`), "°C", 1, 0, normalGap},                                // Operación → Host
	{regexp.MustCompile(`^host\.undervoltage$`), "0/1", 0, 0, normalGap},                              // Operación → Host
}

// Salen de puertos_muestras y muestras, que ya se guardan: no ocupan nada más.
var (
	ratePort   = regexp.MustCompile(`^sw(?:-(` + keyName + `))?\.(` + portName + `)\.(in|out|discards)$`)
	wifiSignal = regexp.MustCompile(`^wifi\.((?:[0-9a-f]{2}:){5}[0-9a-f]{2})\.rssi$`)
)

func classOf(keyName string) (class, bool) {
	if !fromOtherSwitch(keyName) {
		return class{}, false
	}
	for _, c := range classes {
		if c.pattern.MatchString(keyName) {
			return c, true
		}
	}
	return class{}, false
}

// Unidad de una clave; falso si la clave no existe.
func Unit(keyName string) (string, bool) {
	if m := ratePort.FindStringSubmatch(keyName); m != nil && fromOtherSwitch(keyName) {
		if m[3] == "discards" {
			return "packets/h", true
		}
		return "bit/s", true
	}
	if wifiSignal.MatchString(keyName) {
		return "dBm", true
	}
	c, there := classOf(keyName)
	if there && c.unit == "ms o %" {
		c.unit = "ms"
		if strings.HasSuffix(keyName, ".loss") {
			c.unit = "%"
		}
	}
	return c.unit, there
}

func (c class) equal(a, b float64) bool {
	return math.Abs(a-b) <= math.Max(c.abs, c.rel*math.Abs(a))
}
