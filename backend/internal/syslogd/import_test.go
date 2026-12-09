package syslogd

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
func oldLine(received, text string, sev int) string {
	return fmt.Sprintf(`{"recibido":"%s","equipo":"switch","ip":"192.0.2.2","facilidad":"local7","severidad":%d,"nivel":"%s","cisco":"LINK-3-UPDOWN","texto":"%s","crudo":"51: %%LINK-3-UPDOWN: %s"}`+"\n",
		received, sev, levels[sev], text, text)
}

func TestImportPreviousSyslog(t *testing.T) {
	ctx := context.Background()
	timezone := time.FixedZone("x", -6*3600)
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, timezone)
	de, a := t.TempDir(), filepath.Join(t.TempDir(), "syslog")
	set := func(root, rpath, d string) {
		t.Helper()
		p := filepath.Join(root, rpath)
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
	day := func(d int, h string) string { return fmt.Sprintf("2026-06-%02dT%s.123456-06:00", d, h) }
	set(de, "switch/2026-06/2026-06-05.jsonl.zst", z(oldLine(day(5, "08:00:00"), "cinco a", 3)+oldLine(day(5, "09:00:00"), "cinco b", 3)))
	set(de, "switch/2026-06/2026-06-08.jsonl", oldLine(day(8, "08:00:00"), "ocho", 6)+"{roto\n"+oldLine(day(8, "08:01:00"), "ruido", 7)+oldLine(day(7, "08:01:00"), "otro dia", 3)+
		strings.Replace(oldLine(day(8, "08:02:00"), "ip mala", 3), "192.0.2.2", "x", 1)+oldLine(day(8, "08:03:00"), strings.Repeat("g", maxMessage+1), 3))
	set(de, "switch/2026-06/2026-06-08.jsonl.zst", z(oldLine(day(8, "08:00:00"), "ocho", 6))) // copia a medias del mismo archivo: no se duplica
	set(de, "switch/2026-06/2026-06-09.jsonl", oldLine(day(9, "08:00:00"), "nueve viejo", 3)+oldLine(day(9, "15:00:00"), "nueve repetido", 3))
	set(de, "switch/2026-06/2026-06-10.jsonl", oldLine(day(10, "08:00:00"), "hoy sigue escribiendo", 3))
	set(de, "switch/2025-01/2025-01-05.jsonl", oldLine("2025-01-05T08:00:00.000000-06:00", "viejisimo", 3))
	set(de, "switch/LEEME.md", "x")
	set(de, "NO VALE/2026-06/2026-06-08.jsonl", oldLine(day(8, "08:00:00"), "carpeta mala", 3))
	outside := t.TempDir()
	set(outside, "2026-06-07.jsonl", oldLine(day(7, "08:00:00"), "por enlace", 3))
	os.Symlink(filepath.Join(outside, "2026-06-07.jsonl"), filepath.Join(de, "switch/2026-06/2026-06-07.jsonl"))
	os.Symlink(filepath.Join(de, "switch"), filepath.Join(de, "ewc"))
	// aquí ya se recibía desde el 9 a las 14:00
	set(a, "switch/2026-06/2026-06-09.jsonl.zst", z(oldLine(day(9, "14:00:00"), "nueve propio", 3)))
	set(a, "switch/2026-06/2026-06-09.jsonl", oldLine(day(9, "16:00:00"), "nueve tarde", 3))

	texts := func() string {
		t.Helper()
		m, err := Between(ctx, a, now.AddDate(-2, 0, 0), now, "LINK")
		if err != nil {
			t.Fatal(err)
		}
		var r []string
		for _, x := range m {
			r = append(r, x.Text)
			if x.Device != "switch" {
				t.Error(x)
			}
		}
		return strings.Join(r, " | ")
	}
	const want = "cinco a | cinco b | ocho | nueve viejo | nueve propio | nueve tarde"
	n, skipped, err := Import(ctx, de, a, now)
	if err != nil || n != 4 || texts() != want {
		t.Fatal(n, skipped, err, texts())
	}
	for _, s := range []string{"2026-06-07.jsonl", "ewc", "switch/2026-06/2026-06-08.jsonl: no entraron: de otro día: 1, de severidad 7: 1, ilegibles o fuera de forma: 2, muy largos: 1"} {
		if !strings.Contains(strings.Join(skipped, "\n"), s) {
			t.Error("no dijo que saltó", s, skipped)
		}
	}
	if i, err := os.Stat(filepath.Join(a, "switch/2026-06/2026-06-05.jsonl.zst")); err != nil || i.Mode().Perm() != 0o640 {
		t.Error("se guarda comprimido", i, err)
	}
	for range 2 { // se repite sin duplicar
		if n, _, err = Import(ctx, de, a, now); err != nil || n != 0 || texts() != want {
			t.Fatal(n, err, texts())
		}
	}
	if err := Sort(a, now, 0, true); err != nil || texts() != want {
		t.Fatal(err, texts())
	}
	if f, _ := filepath.Glob(filepath.Join(a, "switch/2026-06/.*")); len(f) != 0 {
		t.Error("quedaron temporales", f)
	}
	// al día siguiente, lo que faltaba de hoy
	if n, _, err = Import(ctx, de, a, now.AddDate(0, 0, 1)); err != nil || n != 1 || texts() != want+" | hoy sigue escribiendo" {
		t.Fatal(n, err, texts())
	}
	// con el tope ya lleno no entra nada: lo reciente no se borra por lo viejo
	b := t.TempDir()
	set(b, "switch/2026-06/2026-06-09.jsonl", oldLine(day(9, "16:00:00"), "propio", 3))
	if n, skipped, err = imp(ctx, de, b, now, 10); err != nil || n != 0 || !strings.Contains(strings.Join(skipped, ""), "tope") {
		t.Fatal(n, skipped, err)
	}
	link := filepath.Join(t.TempDir(), "enlace")
	os.Symlink(de, link)
	if _, _, err := Import(ctx, link, t.TempDir(), now); err == nil {
		t.Error("la carpeta no puede ser un enlace")
	}
}

func aDay(t *testing.T, files map[string]string) (de string, now time.Time) {
	t.Helper()
	de = t.TempDir()
	os.MkdirAll(filepath.Join(de, "switch/2026-06"), 0o750)
	for n, d := range files {
		if err := os.WriteFile(filepath.Join(de, "switch/2026-06", n), []byte(d), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	return de, time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
}

// Lo que rsyslog ya guardó entra completo: el cupo por ráfaga es solo al recibir.
func TestImportSyslogWithoutSlot(t *testing.T) {
	var b strings.Builder
	for i := range 2 * byWindow {
		b.WriteString(oldLine(fmt.Sprintf("2026-06-08T08:00:%02d.000000+00:00", i/100), "x", 3)) // 600 en 6 s
	}
	de, now := aDay(t, map[string]string{"2026-06-08.jsonl": b.String()})
	n, skipped, err := Import(context.Background(), de, t.TempDir(), now)
	if err != nil || n != 2*byWindow || len(skipped) != 0 {
		t.Fatal(n, skipped, err)
	}
}

// El tope de tamaño total se respeta contando lo que entraría, y lo que no entró se dice: cuántos días y cuáles.
func TestImportSyslogWithLimit(t *testing.T) {
	noise := make([]byte, 3000)
	rand.Read(noise)
	day := func(d int) string {
		return oldLine(fmt.Sprintf("2026-06-%02dT08:00:00.000000+00:00", d), hex.EncodeToString(noise), 3)
	}
	de, now := aDay(t, map[string]string{"2026-06-05.jsonl": day(5), "2026-06-06.jsonl": day(6), "2026-06-07.jsonl": day(7), "2026-06-08.jsonl": day(8)})
	a := t.TempDir()
	n, skipped, err := imp(context.Background(), de, a, now, 10_000) // cada día pesa unos 3 KB comprimido… dos veces (texto y crudo)
	p, _ := weight(a)
	if err != nil || n == 0 || n == 4 || p > 10_000 {
		t.Fatal(n, p, skipped, err)
	}
	if len(skipped) != 1 || !strings.Contains(skipped[0], fmt.Sprintf("%d días no entraron", 4-n)) || !strings.Contains(skipped[0], "2026-06-05") {
		t.Error(skipped)
	}
	if f, _ := filepath.Glob(filepath.Join(a, "switch/2026-06/.*")); len(f) != 0 {
		t.Error("quedaron temporales", f)
	}
}

// Comprimido y sin comprimir del mismo día con cosas distintas: valen los dos. Un comprimido cortado se dice.
func TestImportSyslogTwoFilesOfDay(t *testing.T) {
	z := func(s string) string {
		var b bytes.Buffer
		w, _ := zstd.NewWriter(&b)
		w.Write([]byte(s))
		w.Close()
		return b.String()
	}
	in := func(h, x string) string { return oldLine("2026-06-08T"+h+".000000+00:00", x, 3) }
	sees := func(what string, n int, said string, files map[string]string) {
		t.Helper()
		de, now := aDay(t, files)
		a := t.TempDir()
		k, skipped, err := Import(context.Background(), de, a, now)
		if err != nil || k != n || !strings.Contains(strings.Join(skipped, "\n"), said) || said == "" && len(skipped) > 0 {
			t.Errorf("%s: %d %v %v", what, k, skipped, err)
		}
	}
	tomorrow, late := in("08:00:00", "uno")+in("09:00:00", "dos"), in("18:00:00", "tres")
	sees("siguió después de comprimirse", 3, "", map[string]string{"2026-06-08.jsonl.zst": z(tomorrow), "2026-06-08.jsonl": late})
	sees("copia a medias", 3, "", map[string]string{"2026-06-08.jsonl.zst": z(tomorrow), "2026-06-08.jsonl": tomorrow + late})
	sees("comprimido vacío", 2, "", map[string]string{"2026-06-08.jsonl.zst": "", "2026-06-08.jsonl": tomorrow})
	length := z(strings.Repeat(tomorrow, 200))
	sees("comprimido cortado", 0, "a medias", map[string]string{"2026-06-08.jsonl.zst": length[:len(length)-40]})
}
