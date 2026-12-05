package syslogred

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"
)

// Ordenar comprime los días cerrados, borra lo de más de 6 meses y, si todo pasa del tope, los días más viejos. Diario.
// Sin hora de fiar solo se respeta el tope de tamaño.
// tope en bytes; 0, el de siempre (2 GB).
func Ordenar(carpeta string, ahora time.Time, tope int64, horaBuena bool) error {
	return ordenar(carpeta, ahora, cmp.Or(tope, topeBytes), horaBuena)
}

func ordenar(carpeta string, ahora time.Time, tope int64, horaBuena bool) error {
	type dia struct {
		ruta  string
		bytes int64
	}
	hoy, corte := ahora.Format("2006-01-02"), ahora.AddDate(0, 0, -dias).Format("2006-01-02")
	var guardados []dia
	var total int64
	err := filepath.WalkDir(carpeta, func(ruta string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		n := d.Name()
		if strings.HasPrefix(n, temporalPrevio) { // de un importador que se cortó
			i, err := d.Info()
			if err != nil || ahora.Sub(i.ModTime()) <= quietoParaZ {
				return err
			}
			return os.Remove(ruta)
		}
		fecha := strings.TrimSuffix(strings.TrimSuffix(n, ".zst"), ".jsonl")
		if _, err := time.Parse("2006-01-02", fecha); err != nil || !strings.Contains(n, ".jsonl") {
			return nil // LEEME.md y lo ajeno no se toca
		}
		if horaBuena && fecha < corte {
			return os.Remove(ruta)
		}
		i, err := d.Info()
		if err != nil {
			return err
		}
		if strings.HasSuffix(n, ".jsonl") && horaBuena && fecha != hoy && ahora.Sub(i.ModTime()) > quietoParaZ {
			if ruta, err = comprimir(ruta); err != nil {
				return err
			}
			if i, err = os.Stat(ruta); err != nil {
				return err
			}
		}
		guardados = append(guardados, dia{ruta, i.Size()})
		total += i.Size()
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	sort.Slice(guardados, func(i, j int) bool { return filepath.Base(guardados[i].ruta) < filepath.Base(guardados[j].ruta) })
	for _, g := range guardados {
		if total <= tope || strings.HasPrefix(filepath.Base(g.ruta), hoy) {
			break
		}
		if err := os.Remove(g.ruta); err != nil {
			return err
		}
		total -= g.bytes
	}
	return nil
}

// comprimir: lo de una corrida interrumpida quedó en .parcial y se rehace; el original se borra solo cuando el comprimido quedó entero.
func comprimir(ruta string) (string, error) {
	e, err := os.Open(ruta)
	if err != nil {
		return "", err
	}
	defer e.Close()
	destino, parcial := ruta+".zst", ruta+".zst.parcial"
	s, err := os.OpenFile(parcial, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
	if err != nil {
		return "", err
	}
	if antes, err := os.Open(destino); err == nil { // el día ya tenía lo suyo comprimido (el servidor arrancó con el reloj atrasado): se conserva y se agrega
		_, err = antes.WriteTo(s)
		if err = errors.Join(err, antes.Close()); err != nil {
			return "", errors.Join(err, s.Close(), os.Remove(parcial))
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", errors.Join(err, s.Close(), os.Remove(parcial))
	}
	z, err := zstd.NewWriter(s, zstd.WithEncoderConcurrency(1), zstd.WithWindowSize(1<<20))
	if err != nil {
		return "", errors.Join(err, s.Close())
	}
	_, err = e.WriteTo(z)
	if err = errors.Join(err, z.Close(), s.Sync(), s.Close()); err != nil {
		return "", errors.Join(err, os.Remove(parcial))
	}
	if err := os.Rename(parcial, destino); err != nil {
		return "", err
	}
	return destino, os.Remove(ruta)
}
