package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"

	"tonatiuh/backend/internal/reports"
	"tonatiuh/backend/internal/texts"
)

const (
	maxArchives = 64 << 10 // lo que escribe release/respaldos/respaldo.py no llega a 1 KB
	maxWarning  = 300
)

// avisos es lo que release deja dicho para Salud (solo lectura), lo urgente primero.
func notices(folder string, timezone *time.Location) []reports.Finding {
	return slices.Concat(filterWarning(filepath.Join(folder, "filter.json"), timezone), archivesWarning(filepath.Join(folder, "archives.json"), timezone), mqttWarning(filepath.Join(folder, "mqtt.json"), timezone))
}

// leerAviso de un archivo {cuando, aviso}. Ausente, dañado o enorme: no hay aviso y Salud sigue. La hora es cero si no la trae.
func readWarning(rpath string) (warning string, when time.Time) {
	f, err := os.OpenFile(rpath, os.O_RDONLY|syscall.O_NONBLOCK, 0) // abrir una tubería no espera a quien escriba
	if err != nil {
		return "", when
	}
	defer f.Close()
	if i, err := f.Stat(); err != nil || !i.Mode().IsRegular() {
		return "", when
	}
	d, err := io.ReadAll(io.LimitReader(f, maxArchives+1))
	if err != nil || len(d) > maxArchives {
		return "", when
	}
	var x struct{ When, Warning string }
	if json.Unmarshal(d, &x) != nil {
		return "", when
	}
	t := []rune(strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, x.Warning)))
	when, _ = time.Parse(time.RFC3339, x.When)
	return string(t[:min(len(t), maxWarning)]), when
}

// avisoFiltro: lo que Docker publica está sin filtro por red.
func filterWarning(rpath string, timezone *time.Location) []reports.Finding {
	t, when := readWarning(rpath)
	if t == "" {
		return nil
	}
	h := reports.Finding{Level: "problem", Rule: "filter", Object: "Filtro de red del servidor", What: t, Review: "En el servidor, «tonatiuh estado»; manual de instalación"}
	h.Texts = texts.Texts{"object": texts.T("finding.object.filter"), "what": texts.T("finding.filter.what", "warning", t), "review": texts.T("finding.filter.review")}
	if !when.IsZero() {
		h.Review += " (visto el " + when.In(timezone).Format("02/01/2006 15:04") + ")"
		h.Texts = h.Texts.Con("review", texts.T("finding.filter.review_when", "when", when.UTC().Format(time.RFC3339)))
	}
	return []reports.Finding{h}
}

// avisoCopias es lo que release dice de las copias cifradas.
func archivesWarning(rpath string, timezone *time.Location) []reports.Finding {
	t, when := readWarning(rpath)
	if t == "" {
		return nil
	}
	h := reports.Finding{Level: "review", Rule: "archives", Object: "Copias de la app", What: t, Review: "Manual de restauración, «Preparar»"}
	h.Texts = texts.Texts{"object": texts.T("finding.object.archives"), "what": texts.T("finding.archives.what", "warning", t), "review": texts.T("finding.archives.review")}
	if !when.IsZero() {
		h.Review += " (dicho por la copia del " + when.In(timezone).Format("02/01/2006 15:04") + ")"
		h.Texts = h.Texts.Con("review", texts.T("finding.archives.review_when", "when", when.UTC().Format(time.RFC3339)))
	}
	return []reports.Finding{h}
}

// avisoMQTT: el certificado de 8883 (los agentes) no se pudo renovar y vence pronto. Lo dice Release, como el filtro.
func mqttWarning(rpath string, timezone *time.Location) []reports.Finding {
	t, when := readWarning(rpath)
	if t == "" {
		return nil
	}
	h := reports.Finding{Level: "review", Rule: "mqtt", Object: "Certificado del MQTT de los agentes", What: t, Review: "En el servidor, «tonatiuh estado»; manual de instalación"}
	h.Texts = texts.Texts{"object": texts.T("finding.object.mqtt"), "what": texts.T("finding.mqtt.what", "warning", t), "review": texts.T("finding.filter.review")}
	if !when.IsZero() {
		h.Review += " (visto el " + when.In(timezone).Format("02/01/2006 15:04") + ")"
		h.Texts = h.Texts.Con("review", texts.T("finding.filter.review_when", "when", when.UTC().Format(time.RFC3339)))
	}
	return []reports.Finding{h}
}
