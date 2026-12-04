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

	"tonatiuh/backend/internal/informes"
	"tonatiuh/backend/internal/textos"
)

const (
	maxCopias = 64 << 10 // lo que escribe release/respaldos/respaldo.py no llega a 1 KB
	maxAviso  = 300
)

// avisos es lo que release deja dicho para Salud (solo lectura), lo urgente primero.
func avisos(carpeta string, zona *time.Location) []informes.Hallazgo {
	return slices.Concat(avisoFiltro(filepath.Join(carpeta, "filtro.json"), zona), avisoCopias(filepath.Join(carpeta, "copias.json"), zona), avisoMQTT(filepath.Join(carpeta, "mqtt.json"), zona))
}

// leerAviso de un archivo {cuando, aviso}. Ausente, dañado o enorme: no hay aviso y Salud sigue. La hora es cero si no la trae.
func leerAviso(ruta string) (aviso string, cuando time.Time) {
	f, err := os.OpenFile(ruta, os.O_RDONLY|syscall.O_NONBLOCK, 0) // abrir una tubería no espera a quien escriba
	if err != nil {
		return "", cuando
	}
	defer f.Close()
	if i, err := f.Stat(); err != nil || !i.Mode().IsRegular() {
		return "", cuando
	}
	d, err := io.ReadAll(io.LimitReader(f, maxCopias+1))
	if err != nil || len(d) > maxCopias {
		return "", cuando
	}
	var x struct{ Cuando, Aviso string }
	if json.Unmarshal(d, &x) != nil {
		return "", cuando
	}
	t := []rune(strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, x.Aviso)))
	cuando, _ = time.Parse(time.RFC3339, x.Cuando)
	return string(t[:min(len(t), maxAviso)]), cuando
}

// avisoFiltro: lo que Docker publica está sin filtro por red.
func avisoFiltro(ruta string, zona *time.Location) []informes.Hallazgo {
	t, cuando := leerAviso(ruta)
	if t == "" {
		return nil
	}
	h := informes.Hallazgo{Nivel: "problema", Regla: "filtro", Objeto: "Filtro de red del servidor", Que: t, Revisar: "En el servidor, «tonatiuh estado»; manual de instalación"}
	h.Textos = textos.Textos{"objeto": textos.T("hallazgo.objeto.filtro"), "que": textos.T("hallazgo.filtro.que", "aviso", t), "revisar": textos.T("hallazgo.filtro.revisar")}
	if !cuando.IsZero() {
		h.Revisar += " (visto el " + cuando.In(zona).Format("02/01/2006 15:04") + ")"
		h.Textos = h.Textos.Con("revisar", textos.T("hallazgo.filtro.revisar_cuando", "cuando", cuando.UTC().Format(time.RFC3339)))
	}
	return []informes.Hallazgo{h}
}

// avisoCopias es lo que release dice de las copias cifradas.
func avisoCopias(ruta string, zona *time.Location) []informes.Hallazgo {
	t, cuando := leerAviso(ruta)
	if t == "" {
		return nil
	}
	h := informes.Hallazgo{Nivel: "revisar", Regla: "copias", Objeto: "Copias de la app", Que: t, Revisar: "Manual de restauración, «Preparar»"}
	h.Textos = textos.Textos{"objeto": textos.T("hallazgo.objeto.copias"), "que": textos.T("hallazgo.copias.que", "aviso", t), "revisar": textos.T("hallazgo.copias.revisar")}
	if !cuando.IsZero() {
		h.Revisar += " (dicho por la copia del " + cuando.In(zona).Format("02/01/2006 15:04") + ")"
		h.Textos = h.Textos.Con("revisar", textos.T("hallazgo.copias.revisar_cuando", "cuando", cuando.UTC().Format(time.RFC3339)))
	}
	return []informes.Hallazgo{h}
}

// avisoMQTT: el certificado de 8883 (los agentes, 1.14) no se pudo renovar y vence pronto. Lo dice Release, como el filtro.
func avisoMQTT(ruta string, zona *time.Location) []informes.Hallazgo {
	t, cuando := leerAviso(ruta)
	if t == "" {
		return nil
	}
	h := informes.Hallazgo{Nivel: "revisar", Regla: "mqtt", Objeto: "Certificado del MQTT de los agentes", Que: t, Revisar: "En el servidor, «tonatiuh estado»; manual de instalación"}
	h.Textos = textos.Textos{"objeto": textos.T("hallazgo.objeto.mqtt"), "que": textos.T("hallazgo.mqtt.que", "aviso", t), "revisar": textos.T("hallazgo.filtro.revisar")}
	if !cuando.IsZero() {
		h.Revisar += " (visto el " + cuando.In(zona).Format("02/01/2006 15:04") + ")"
		h.Textos = h.Textos.Con("revisar", textos.T("hallazgo.filtro.revisar_cuando", "cuando", cuando.UTC().Format(time.RFC3339)))
	}
	return []informes.Hallazgo{h}
}
