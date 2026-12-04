package syslogred

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
)

// renglón como lo escribía rsyslog (legado/casa-panel/pi/syslog/rsyslog.conf).
func renglonViejo(recibido, texto string, sev int) string {
	return fmt.Sprintf(`{"recibido":"%s","equipo":"switch","ip":"192.0.2.2","facilidad":"local7","severidad":%d,"nivel":"%s","cisco":"LINK-3-UPDOWN","texto":"%s","crudo":"51: %%LINK-3-UPDOWN: %s"}`+"\n",
		recibido, sev, niveles[sev], texto, texto)
}

func TestImportarSyslogAnterior(t *testing.T) {
	ctx := context.Background()
	zona := time.FixedZone("x", -6*3600)
	ahora := time.Date(2026, 6, 10, 12, 0, 0, 0, zona)
	de, a := t.TempDir(), filepath.Join(t.TempDir(), "syslog")
	pon := func(raiz, ruta, d string) {
		t.Helper()
		p := filepath.Join(raiz, ruta)
		os.MkdirAll(filepath.Dir(p), 0o750)
		if err := os.WriteFile(p, []byte(d), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	z := func(s string) string {
		var b bytes.Buffer
		w, _ := zstd.NewWriter(&b)
		w.Write([]byte(s))
		w.Close()
		return b.String()
	}
	dia := func(d int, h string) string { return fmt.Sprintf("2026-06-%02dT%s.123456-06:00", d, h) }
	pon(de, "switch/2026-06/2026-06-05.jsonl.zst", z(renglonViejo(dia(5, "08:00:00"), "cinco a", 3)+renglonViejo(dia(5, "09:00:00"), "cinco b", 3)))
	pon(de, "switch/2026-06/2026-06-08.jsonl", renglonViejo(dia(8, "08:00:00"), "ocho", 6)+"{roto\n"+renglonViejo(dia(8, "08:01:00"), "ruido", 7)+renglonViejo(dia(7, "08:01:00"), "otro dia", 3)+
		strings.Replace(renglonViejo(dia(8, "08:02:00"), "ip mala", 3), "192.0.2.2", "x", 1)+renglonViejo(dia(8, "08:03:00"), strings.Repeat("g", maxMensaje+1), 3))
	pon(de, "switch/2026-06/2026-06-08.jsonl.zst", z(renglonViejo(dia(8, "08:00:00"), "ocho", 6))) // copia a medias del mismo archivo: no se duplica
	pon(de, "switch/2026-06/2026-06-09.jsonl", renglonViejo(dia(9, "08:00:00"), "nueve viejo", 3)+renglonViejo(dia(9, "15:00:00"), "nueve repetido", 3))
	pon(de, "switch/2026-06/2026-06-10.jsonl", renglonViejo(dia(10, "08:00:00"), "hoy sigue escribiendo", 3))
	pon(de, "switch/2025-01/2025-01-05.jsonl", renglonViejo("2025-01-05T08:00:00.000000-06:00", "viejisimo", 3))
	pon(de, "switch/LEEME.md", "x")
	pon(de, "NO VALE/2026-06/2026-06-08.jsonl", renglonViejo(dia(8, "08:00:00"), "carpeta mala", 3))
	fuera := t.TempDir()
	pon(fuera, "2026-06-07.jsonl", renglonViejo(dia(7, "08:00:00"), "por enlace", 3))
	os.Symlink(filepath.Join(fuera, "2026-06-07.jsonl"), filepath.Join(de, "switch/2026-06/2026-06-07.jsonl"))
	os.Symlink(filepath.Join(de, "switch"), filepath.Join(de, "ewc"))
	// aquí ya se recibía desde el 9 a las 14:00
	pon(a, "switch/2026-06/2026-06-09.jsonl.zst", z(renglonViejo(dia(9, "14:00:00"), "nueve propio", 3)))
	pon(a, "switch/2026-06/2026-06-09.jsonl", renglonViejo(dia(9, "16:00:00"), "nueve tarde", 3))

	textos := func() string {
		t.Helper()
		m, err := Entre(ctx, a, ahora.AddDate(-2, 0, 0), ahora, "LINK")
		if err != nil {
			t.Fatal(err)
		}
		var r []string
		for _, x := range m {
			r = append(r, x.Texto)
			if x.Equipo != "switch" {
				t.Error(x)
			}
		}
		return strings.Join(r, " | ")
	}
	const quiero = "cinco a | cinco b | ocho | nueve viejo | nueve propio | nueve tarde"
	n, saltados, err := Importar(ctx, de, a, ahora)
	if err != nil || n != 4 || textos() != quiero {
		t.Fatal(n, saltados, err, textos())
	}
	for _, s := range []string{"2026-06-07.jsonl", "ewc", "switch/2026-06/2026-06-08.jsonl: no entraron: de otro día: 1, de severidad 7: 1, ilegibles o fuera de forma: 2, muy largos: 1"} {
		if !strings.Contains(strings.Join(saltados, "\n"), s) {
			t.Error("no dijo que saltó", s, saltados)
		}
	}
	if i, err := os.Stat(filepath.Join(a, "switch/2026-06/2026-06-05.jsonl.zst")); err != nil || i.Mode().Perm() != 0o640 {
		t.Error("se guarda comprimido", i, err)
	}
	for range 2 { // se repite sin duplicar
		if n, _, err = Importar(ctx, de, a, ahora); err != nil || n != 0 || textos() != quiero {
			t.Fatal(n, err, textos())
		}
	}
	if err := Ordenar(a, ahora, 0, true); err != nil || textos() != quiero {
		t.Fatal(err, textos())
	}
	if f, _ := filepath.Glob(filepath.Join(a, "switch/2026-06/.*")); len(f) != 0 {
		t.Error("quedaron temporales", f)
	}
	// al día siguiente, lo que faltaba de hoy
	if n, _, err = Importar(ctx, de, a, ahora.AddDate(0, 0, 1)); err != nil || n != 1 || textos() != quiero+" | hoy sigue escribiendo" {
		t.Fatal(n, err, textos())
	}
	// con el tope ya lleno no entra nada: lo reciente no se borra por lo viejo
	b := t.TempDir()
	pon(b, "switch/2026-06/2026-06-09.jsonl", renglonViejo(dia(9, "16:00:00"), "propio", 3))
	if n, saltados, err = importar(ctx, de, b, ahora, 10); err != nil || n != 0 || !strings.Contains(strings.Join(saltados, ""), "tope") {
		t.Fatal(n, saltados, err)
	}
	enlace := filepath.Join(t.TempDir(), "enlace")
	os.Symlink(de, enlace)
	if _, _, err := Importar(ctx, enlace, t.TempDir(), ahora); err == nil {
		t.Error("la carpeta no puede ser un enlace")
	}
}

func unDia(t *testing.T, archivos map[string]string) (de string, ahora time.Time) {
	t.Helper()
	de = t.TempDir()
	os.MkdirAll(filepath.Join(de, "switch/2026-06"), 0o750)
	for n, d := range archivos {
		if err := os.WriteFile(filepath.Join(de, "switch/2026-06", n), []byte(d), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	return de, time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
}

// Lo que rsyslog ya guardó entra completo: el cupo por ráfaga es solo al recibir.
func TestImportarSyslogSinCupo(t *testing.T) {
	var b strings.Builder
	for i := range 2 * porVentana {
		b.WriteString(renglonViejo(fmt.Sprintf("2026-06-08T08:00:%02d.000000+00:00", i/100), "x", 3)) // 600 en 6 s
	}
	de, ahora := unDia(t, map[string]string{"2026-06-08.jsonl": b.String()})
	n, saltados, err := Importar(context.Background(), de, t.TempDir(), ahora)
	if err != nil || n != 2*porVentana || len(saltados) != 0 {
		t.Fatal(n, saltados, err)
	}
}

// El tope de tamaño total se respeta contando lo que entraría, y lo que no entró se dice: cuántos días y cuáles.
func TestImportarSyslogConTope(t *testing.T) {
	ruido := make([]byte, 3000)
	rand.Read(ruido)
	dia := func(d int) string {
		return renglonViejo(fmt.Sprintf("2026-06-%02dT08:00:00.000000+00:00", d), hex.EncodeToString(ruido), 3)
	}
	de, ahora := unDia(t, map[string]string{"2026-06-05.jsonl": dia(5), "2026-06-06.jsonl": dia(6), "2026-06-07.jsonl": dia(7), "2026-06-08.jsonl": dia(8)})
	a := t.TempDir()
	n, saltados, err := importar(context.Background(), de, a, ahora, 10_000) // cada día pesa unos 3 KB comprimido… dos veces (texto y crudo)
	p, _ := peso(a)
	if err != nil || n == 0 || n == 4 || p > 10_000 {
		t.Fatal(n, p, saltados, err)
	}
	if len(saltados) != 1 || !strings.Contains(saltados[0], fmt.Sprintf("%d días no entraron", 4-n)) || !strings.Contains(saltados[0], "2026-06-05") {
		t.Error(saltados)
	}
	if f, _ := filepath.Glob(filepath.Join(a, "switch/2026-06/.*")); len(f) != 0 {
		t.Error("quedaron temporales", f)
	}
}

// Comprimido y sin comprimir del mismo día con cosas distintas: valen los dos. Un comprimido cortado se dice.
func TestImportarSyslogDosArchivosDelDia(t *testing.T) {
	z := func(s string) string {
		var b bytes.Buffer
		w, _ := zstd.NewWriter(&b)
		w.Write([]byte(s))
		w.Close()
		return b.String()
	}
	en := func(h, x string) string { return renglonViejo("2026-06-08T"+h+".000000+00:00", x, 3) }
	ve := func(que string, n int, dicho string, archivos map[string]string) {
		t.Helper()
		de, ahora := unDia(t, archivos)
		a := t.TempDir()
		k, saltados, err := Importar(context.Background(), de, a, ahora)
		if err != nil || k != n || !strings.Contains(strings.Join(saltados, "\n"), dicho) || dicho == "" && len(saltados) > 0 {
			t.Errorf("%s: %d %v %v", que, k, saltados, err)
		}
	}
	mañana, tarde := en("08:00:00", "uno")+en("09:00:00", "dos"), en("18:00:00", "tres")
	ve("siguió después de comprimirse", 3, "", map[string]string{"2026-06-08.jsonl.zst": z(mañana), "2026-06-08.jsonl": tarde})
	ve("copia a medias", 3, "", map[string]string{"2026-06-08.jsonl.zst": z(mañana), "2026-06-08.jsonl": mañana + tarde})
	ve("comprimido vacío", 2, "", map[string]string{"2026-06-08.jsonl.zst": "", "2026-06-08.jsonl": mañana})
	largo := z(strings.Repeat(mañana, 200))
	ve("comprimido cortado", 0, "a medias", map[string]string{"2026-06-08.jsonl.zst": largo[:len(largo)-40]})
}
