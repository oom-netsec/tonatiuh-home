// Package compat reads what Tonatiuh 0.3 wrote in Spanish: JSON keys and closed-vocabulary values kept in the databases and files,
// metric keys, settings keys and the audit log's «what». The 0.4 migration rewrites stored data with it, and the readers of things that
// can't be rewritten (the hash-chained audit log, format-1 exports, agents still on protocol v1) translate on the fly. Until 1.0.
package compat

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Key is the 0.4 name of a JSON key 0.3 wrote; an unknown key is returned as it is.
func Key(k string) string {
	if n, ok := keys[k]; ok {
		return n
	}
	return k
}

// Value is the 0.4 value of a closed-vocabulary value 0.3 stored; anything else is returned as it is.
func Value(v string) string {
	if n, ok := values[v]; ok {
		return n
	}
	return v
}

// JSON rewrites a JSON document written by 0.3: every key gets its 0.4 name, and the values of closed vocabularies (the keys in
// enumKeys) their 0.4 value. Free text is never touched. A room's «fondo» is its depth (a number), a floor's its background (an object).
// The empty string stays empty; broken JSON is an error, so nothing is half-rewritten.
func JSON(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return raw, nil
	}
	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return "", err
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(walk(v, "")); err != nil {
		return "", err
	}
	return strings.TrimSuffix(b.String(), "\n"), nil
}

func walk(v any, key string) any {
	switch x := v.(type) {
	case map[string]any:
		m := make(map[string]any, len(x))
		for k, val := range x {
			n := Key(k)
			switch k {
			case "fondo":
				n = "background"
				if _, isNumber := val.(json.Number); isNumber {
					n = "depth"
				}
			case "corre": // a plan caught mid-run: its run (an object), 0.4's «runs»
				if _, run := val.(map[string]any); run {
					n = "runs"
				}
			case "tema": // an agent's MQTT topic, or the screen's theme
				n = "theme"
				if _, agent := x["usuario"]; agent {
					n = "topic"
				}
			}
			m[n] = walk(val, n)
		}
		return m
	case []any:
		for i := range x {
			x[i] = walk(x[i], key)
		}
		return x
	case string:
		if key == "metric" { // a panel piece's metric (net.bajada → net.download)
			return Metric(x)
		}
		if enumKeys[key] {
			return Value(x)
		}
		return x
	}
	return v
}

var metricKeys = map[string]string{
	"net.bajada": "net.download", "net.subida": "net.upload", "net.consumo_bajada": "net.usage_download", "net.consumo_subida": "net.usage_upload",
	"net.latencia": "net.latency", "net.perdida": "net.loss", "net.proveedor_falla": "net.provider_outage", "net.puerta.latencia": "net.gateway.latency",
	"net.puerta.perdida": "net.gateway.loss", "host.bajo_voltaje": "host.undervoltage", "host.temperatura": "host.temperature",
	"sw.temperatura": "sw.temperature", "tplink.medido": "tplink.measured",
}

var metricSuffixes = map[string]string{
	".clientes": ".clients", ".descartes": ".discards", ".entrada": ".in", ".salida": ".out", ".latencia": ".latency", ".perdida": ".loss",
	".poe_uso_w": ".poe_used_w", ".uso_canal": ".channel_utilization", ".temperatura": ".temperature",
}

// Metric is the 0.4 key of a metric 0.3 stored (net.bajada → net.download, sw.<port>.entrada → sw.<port>.in, …).
func Metric(k string) string {
	if n, ok := metricKeys[k]; ok {
		return n
	}
	if i := strings.LastIndex(k, "."); i > 0 {
		if s, ok := metricSuffixes[k[i:]]; ok {
			return k[:i] + s
		}
	}
	return k
}

var settingKeys = map[string]string{"red": "network", "acerca desde": "about since", "version desde": "version since"}

var settingPrefixes = []struct{ old, new string }{
	{"pared panel ", "wall panel "}, {"paneles ", "panels "}, {"programada ", "scheduled_change "}, {"silencio ", "silence "},
	{"agente ", "agent "}, {"bloqueo ", "block "}, {"ficha ", "profile "}, {"respaldo_fallas ", "backup_failures "},
	{"respaldo previo ", "backup previous "}, {"importado ", "imported "},
}

// SettingKey is the 0.4 key of a row of the settings table written by 0.3.
func SettingKey(k string) string {
	if n, ok := settingKeys[k]; ok {
		return n
	}
	for _, p := range settingPrefixes {
		if strings.HasPrefix(k, p.old) {
			return p.new + k[len(p.old):]
		}
	}
	return k
}

// AuditWhat is the 0.4 «what» of an audit-log entry written by 0.3. The entries themselves are never rewritten (the log is
// hash-chained): the API translates them when it reads them.
func AuditWhat(s string) string {
	if n, ok := auditWhat[s]; ok {
		return n
	}
	return s
}

// AuditWhatBefore lists the «what» values 0.3 wrote that read as s, to find old entries by their 0.4 value.
func AuditWhatBefore(s string) []any {
	var r []any
	for old, n := range auditWhat {
		if n == s {
			r = append(r, old)
		}
	}
	return r
}
