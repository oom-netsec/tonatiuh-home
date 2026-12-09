package inventory

import (
	"context"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
)

func s(t string) *string { return &t }

func TestTokenOutboundAndRound(t *testing.T) {
	v, b := file(t)
	a := Actor{Who: "admin", Since: "192.0.2.9"}
	e, err := v.Create(t.Context(), a, New{Name: "Switch", Type: "switch"})
	if err != nil {
		t.Fatal(err)
	}
	if n := profilesAccount(t, b); n != 0 {
		t.Error("sin ficha no se guarda nada", n)
	}
	e, err = v.Edit(t.Context(), a, e.ID, e.Revision, &New{Name: "Switch", Type: "switch", Token: NewToken{Serial: s(" EJ1 "), Purchase: s("2025-03-01"), Warranty: s("2027-03-01"), Labels: &[]string{"Sala", " sala ", "red  de   casa"},
		Documents: &[]Document{{"Manual", "enlace", "https://ejemplo.invalid/m"}, {"Nota", "nota", "uno\ndos"}}}})
	if err != nil || e.Serial != "EJ1" || strings.Join(e.Labels, "|") != "Sala|red de casa" || len(e.Documents) != 2 {
		t.Fatalf("%v %+v", err, e)
	}
	l, err := v.Revisions(t.Context(), "equipo", e.ID, 0, 1)
	if err != nil || l[0].Summary != "Cambió serie, compra, garantia, etiquetas, documentos de Switch" {
		t.Error(err, l[0].Summary)
	}
	x, err := v.Written(t.Context(), e, "serie", "softwareVersion")
	if err != nil || x["serie"].Who != "admin" || x["softwareVersion"].Who != "" {
		t.Error(x, err)
	}
	// lo que no se manda no cambia; lo vacío se quita
	e, err = v.Edit(t.Context(), Actor{Who: "otra"}, e.ID, e.Revision, &New{Name: "Switch 2", Type: "switch"})
	if err != nil || e.Serial != "EJ1" || e.Purchase == "" {
		t.Fatalf("%v %+v", err, e)
	}
	if x, err := v.Written(t.Context(), e, "serie"); err != nil || x["serie"].Who != "admin" {
		t.Error("lo puso quien lo puso", x, err)
	}
	if err := v.reload(t.Context()); err != nil || v.Snapshot().Device(e.ID).Serial != "EJ1" {
		t.Error("no se guardó", err)
	}
	e, err = v.Edit(t.Context(), a, e.ID, e.Revision, &New{Name: "Switch 2", Type: "switch", Token: NewToken{Serial: s(""), Purchase: s(""), Warranty: s(""), Labels: &[]string{}, Documents: &[]Document{}}})
	if err != nil || e.Serial != "" || e.Labels != nil || profilesAccount(t, b) != 0 {
		t.Fatalf("%v %+v", err, e)
	}
	// se deshace como todo
	l, _ = v.Revisions(t.Context(), "equipo", e.ID, 0, 1)
	if _, err := v.Undo(t.Context(), a, l[0].ID); err != nil || v.Snapshot().Device(e.ID).Serial != "EJ1" || len(v.Snapshot().Device(e.ID).Documents) != 2 {
		t.Error(err)
	}
	if err := v.Delete(t.Context(), a, e.ID, "Switch 2"); err != nil || profilesAccount(t, b) != 0 {
		t.Error("borrado, no deja ficha", err)
	}
	l, _ = v.Revisions(t.Context(), "equipo", e.ID, 0, 1)
	if _, err := v.Undo(t.Context(), a, l[0].ID); err != nil || v.Snapshot().Device(e.ID).Serial != "EJ1" {
		t.Error(err)
	}
}

func TestInvalidToken(t *testing.T) {
	length := strings.Repeat("x", 25)
	many, docs := []string{}, []Document{}
	for i := range 13 {
		many = append(many, string(rune('a'+i)))
		docs = append(docs, Document{"t", "nota", "x"})
	}
	link := func(u string) NewToken { return NewToken{Documents: &[]Document{{"t", "enlace", u}}} }
	for n, x := range map[string]struct {
		f       NewToken
		keyName string
	}{
		"serie larga":       {NewToken{Serial: s(strings.Repeat("x", 65))}, "error.equipo.hasta"},
		"control":           {NewToken{SoftwareVersion: s("a\x00b")}, "error.equipo.control"},
		"30 de febrero":     {NewToken{Purchase: s("2026-02-30")}, "error.ficha.fecha"},
		"garantía antes":    {NewToken{Purchase: s("2026-02-02"), Warranty: s("2026-02-01")}, "error.ficha.garantia"},
		"etiqueta vacía":    {NewToken{Labels: &[]string{"  "}}, "error.ficha.etiqueta"},
		"etiqueta larga":    {NewToken{Labels: &[]string{length}}, "error.ficha.etiqueta"},
		"etiqueta control":  {NewToken{Labels: &[]string{"a\tb"}}, "error.ficha.etiqueta"},
		"etiquetas":         {NewToken{Labels: &many}, "error.ficha.etiquetas"},
		"documentos":        {NewToken{Documents: &docs}, "error.ficha.documentos"},
		"sin título":        {NewToken{Documents: &[]Document{{" ", "nota", "x"}}}, "error.ficha.documento"},
		"otro tipo":         {NewToken{Documents: &[]Document{{"t", "archivo", "x"}}}, "error.ficha.documento"},
		"sin valor":         {NewToken{Documents: &[]Document{{"t", "nota", "\n"}}}, "error.ficha.documento"},
		"javascript":        {link("javascript:alert(1)"), "error.ficha.enlace"},
		"data":              {link("data:text/html,x"), "error.ficha.enlace"},
		"archivo":           {link("file:///etc/passwd"), "error.ficha.enlace"},
		"con clave":         {link("https://u:p@ejemplo.invalid"), "error.ficha.enlace"},
		"http a internet":   {link("http://ejemplo.invalid/"), "error.ficha.enlace"},
		"http a IP ajena":   {link("http://203.0.113.9/"), "error.ficha.enlace"},
		"sin equipo":        {link("https:///x"), "error.ficha.enlace"},
		"con comillas":      {link(`https://ejemplo.invalid/"x`), "error.ficha.enlace"},
		"IP en decimal":     {link("http://134744072/"), "error.ficha.enlace"},
		"IP en hex":         {link("http://0x08080808/"), "error.ficha.enlace"},
		"IP en octal":       {link("http://010.8.8.8/"), "error.ficha.enlace"},
		"IP corta":          {link("http://10.1/"), "error.ficha.enlace"},
		"punto ideográfico": {link("http://example。com/"), "error.ficha.enlace"},
		"punto codificado":  {link("http://example%E3%80%82com/"), "error.ficha.enlace"},
		"IP pública .local": {link("http://8.8.8.8.local/"), "error.ficha.enlace"},
		"solo dígitos .lan": {link("http://12345.lan/"), "error.ficha.enlace"},
		"ñ en el nombre":    {link("http://cámara.local/"), "error.ficha.enlace"},
		"https ideográfico": {link("https://example。com/"), "error.ficha.enlace"},
		"https codificado":  {link("https://example%E3%80%82com/"), "error.ficha.enlace"},
		"varios .local":     {link("http://a.b.local/"), "error.ficha.enlace"},
	} {
		var f Token
		err := x.f.apply(&f)
		if g := fault.De(err); g == nil || g.Text.Key != x.keyName {
			t.Errorf("%s: %v", n, err)
		}
	}
	for _, u := range []string{"https://ejemplo.invalid/a?b=c#d", "http://192.168.1.1/", "http://equipo.local:8080/x", "http://equipo/x", "http://router.lan", "https://[fd00::1]/", "http://10.0.0.1:8080/x", "http://nas-1.local/"} {
		var f Token
		if err := link(u).apply(&f); err != nil {
			t.Error(u, err)
		}
	}
}

func TestDaysOfWarranty(t *testing.T) {
	z, err := time.LoadLocation("Etc/GMT+6")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 2, 3, 0, 0, 0, time.UTC) // allá todavía es 1 de diciembre
	for g, q := range map[string]int{"2026-12-01": 0, "2026-12-25": 24, "2026-11-30": -1, "2027-12-01": 365} {
		if n := (Token{Warranty: g}).WarrantyDays(now, z); n == nil || *n != q {
			t.Error(g, n)
		}
	}
	if (Token{}).WarrantyDays(now, z) != nil {
		t.Error("sin fecha no hay días")
	}
}

// Lo del aparato se queda con el aparato.
func TestTokenToReplace(t *testing.T) {
	v, _ := file(t)
	a := Actor{Who: "admin"}
	e, err := v.Create(t.Context(), a, New{Name: "AP", Type: "ap", MACs: &[]string{"00:00:5e:00:53:04"}, Token: NewToken{Serial: s("EJ4"), Warranty: s("2027-01-01"), SoftwareVersion: s("1"), Labels: &[]string{"sala"}, Documents: &[]Document{{"t", "nota", "x"}}}})
	if err != nil {
		t.Fatal(err)
	}
	n, err := v.Replace(t.Context(), a, e.ID, "00:00:5e:00:53:44", func(string) (Seen, bool) { return Seen{}, true })
	if err != nil || n.Serial+n.Warranty+n.SoftwareVersion != "" || len(n.Documents) != 0 || len(n.Labels) != 1 {
		t.Fatalf("%v %+v", err, n)
	}
	if x := v.Snapshot().Device(e.ID); x.Serial != "EJ4" || len(x.Documents) != 1 {
		t.Errorf("%+v", x)
	}
}

func TestDamagedToken(t *testing.T) {
	v, b := file(t)
	e, err := v.Create(t.Context(), Actor{Who: "x"}, New{Name: "Uno", Type: "tv", Token: NewToken{Serial: s("1")}})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Tx(t.Context(), func(tx db.Querier) error {
		_, err := tx.ExecContext(context.Background(), "UPDATE ajustes SET valor = '{' WHERE clave = ?", tokenKey+e.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := v.reload(t.Context()); err != nil || v.Snapshot().Device(e.ID).Serial != "" {
		t.Error(err)
	}
}

func profilesAccount(t *testing.T, b *db.Base) (n int) {
	t.Helper()
	if err := b.Reads().QueryRowContext(t.Context(), "SELECT COUNT(*) FROM ajustes WHERE clave LIKE 'ficha %'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func file(t *testing.T) (*Inventory, *db.Base) {
	t.Helper()
	v, _, _ := open(t)
	return v, v.b
}
