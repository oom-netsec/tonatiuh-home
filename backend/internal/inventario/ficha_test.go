package inventario

import (
	"context"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/fallo"
)

func s(t string) *string { return &t }

func TestFichaIdaYVuelta(t *testing.T) {
	v, b := fichero(t)
	a := Actor{Quien: "admin", Desde: "192.0.2.9"}
	e, err := v.Crear(t.Context(), a, Nuevo{Nombre: "Switch", Tipo: "switch"})
	if err != nil {
		t.Fatal(err)
	}
	if n := cuentaFichas(t, b); n != 0 {
		t.Error("sin ficha no se guarda nada", n)
	}
	e, err = v.Editar(t.Context(), a, e.ID, e.Revision, &Nuevo{Nombre: "Switch", Tipo: "switch", Ficha: FichaNueva{Serie: s(" EJ1 "), Compra: s("2025-03-01"), Garantia: s("2027-03-01"), Etiquetas: &[]string{"Sala", " sala ", "red  de   casa"},
		Documentos: &[]Documento{{"Manual", "enlace", "https://ejemplo.invalid/m"}, {"Nota", "nota", "uno\ndos"}}}})
	if err != nil || e.Serie != "EJ1" || strings.Join(e.Etiquetas, "|") != "Sala|red de casa" || len(e.Documentos) != 2 {
		t.Fatalf("%v %+v", err, e)
	}
	l, err := v.Revisiones(t.Context(), "equipo", e.ID, 0, 1)
	if err != nil || l[0].Resumen != "Cambió serie, compra, garantia, etiquetas, documentos de Switch" {
		t.Error(err, l[0].Resumen)
	}
	x, err := v.Escrito(t.Context(), e, "serie", "softwareVersion")
	if err != nil || x["serie"].Quien != "admin" || x["softwareVersion"].Quien != "" {
		t.Error(x, err)
	}
	// lo que no se manda no cambia; lo vacío se quita
	e, err = v.Editar(t.Context(), Actor{Quien: "otra"}, e.ID, e.Revision, &Nuevo{Nombre: "Switch 2", Tipo: "switch"})
	if err != nil || e.Serie != "EJ1" || e.Compra == "" {
		t.Fatalf("%v %+v", err, e)
	}
	if x, err := v.Escrito(t.Context(), e, "serie"); err != nil || x["serie"].Quien != "admin" {
		t.Error("lo puso quien lo puso", x, err)
	}
	if err := v.recargar(t.Context()); err != nil || v.Foto().Equipo(e.ID).Serie != "EJ1" {
		t.Error("no se guardó", err)
	}
	e, err = v.Editar(t.Context(), a, e.ID, e.Revision, &Nuevo{Nombre: "Switch 2", Tipo: "switch", Ficha: FichaNueva{Serie: s(""), Compra: s(""), Garantia: s(""), Etiquetas: &[]string{}, Documentos: &[]Documento{}}})
	if err != nil || e.Serie != "" || e.Etiquetas != nil || cuentaFichas(t, b) != 0 {
		t.Fatalf("%v %+v", err, e)
	}
	// se deshace como todo
	l, _ = v.Revisiones(t.Context(), "equipo", e.ID, 0, 1)
	if _, err := v.Deshacer(t.Context(), a, l[0].ID); err != nil || v.Foto().Equipo(e.ID).Serie != "EJ1" || len(v.Foto().Equipo(e.ID).Documentos) != 2 {
		t.Error(err)
	}
	if err := v.Borrar(t.Context(), a, e.ID, "Switch 2"); err != nil || cuentaFichas(t, b) != 0 {
		t.Error("borrado, no deja ficha", err)
	}
	l, _ = v.Revisiones(t.Context(), "equipo", e.ID, 0, 1)
	if _, err := v.Deshacer(t.Context(), a, l[0].ID); err != nil || v.Foto().Equipo(e.ID).Serie != "EJ1" {
		t.Error(err)
	}
}

func TestFichaInvalida(t *testing.T) {
	largo := strings.Repeat("x", 25)
	muchas, docs := []string{}, []Documento{}
	for i := range 13 {
		muchas = append(muchas, string(rune('a'+i)))
		docs = append(docs, Documento{"t", "nota", "x"})
	}
	enlace := func(u string) FichaNueva { return FichaNueva{Documentos: &[]Documento{{"t", "enlace", u}}} }
	for n, x := range map[string]struct {
		f     FichaNueva
		clave string
	}{
		"serie larga":       {FichaNueva{Serie: s(strings.Repeat("x", 65))}, "error.equipo.hasta"},
		"control":           {FichaNueva{SoftwareVersion: s("a\x00b")}, "error.equipo.control"},
		"30 de febrero":     {FichaNueva{Compra: s("2026-02-30")}, "error.ficha.fecha"},
		"garantía antes":    {FichaNueva{Compra: s("2026-02-02"), Garantia: s("2026-02-01")}, "error.ficha.garantia"},
		"etiqueta vacía":    {FichaNueva{Etiquetas: &[]string{"  "}}, "error.ficha.etiqueta"},
		"etiqueta larga":    {FichaNueva{Etiquetas: &[]string{largo}}, "error.ficha.etiqueta"},
		"etiqueta control":  {FichaNueva{Etiquetas: &[]string{"a\tb"}}, "error.ficha.etiqueta"},
		"etiquetas":         {FichaNueva{Etiquetas: &muchas}, "error.ficha.etiquetas"},
		"documentos":        {FichaNueva{Documentos: &docs}, "error.ficha.documentos"},
		"sin título":        {FichaNueva{Documentos: &[]Documento{{" ", "nota", "x"}}}, "error.ficha.documento"},
		"otro tipo":         {FichaNueva{Documentos: &[]Documento{{"t", "archivo", "x"}}}, "error.ficha.documento"},
		"sin valor":         {FichaNueva{Documentos: &[]Documento{{"t", "nota", "\n"}}}, "error.ficha.documento"},
		"javascript":        {enlace("javascript:alert(1)"), "error.ficha.enlace"},
		"data":              {enlace("data:text/html,x"), "error.ficha.enlace"},
		"archivo":           {enlace("file:///etc/passwd"), "error.ficha.enlace"},
		"con clave":         {enlace("https://u:p@ejemplo.invalid"), "error.ficha.enlace"},
		"http a internet":   {enlace("http://ejemplo.invalid/"), "error.ficha.enlace"},
		"http a IP ajena":   {enlace("http://203.0.113.9/"), "error.ficha.enlace"},
		"sin equipo":        {enlace("https:///x"), "error.ficha.enlace"},
		"con comillas":      {enlace(`https://ejemplo.invalid/"x`), "error.ficha.enlace"},
		"IP en decimal":     {enlace("http://134744072/"), "error.ficha.enlace"},
		"IP en hex":         {enlace("http://0x08080808/"), "error.ficha.enlace"},
		"IP en octal":       {enlace("http://010.8.8.8/"), "error.ficha.enlace"},
		"IP corta":          {enlace("http://10.1/"), "error.ficha.enlace"},
		"punto ideográfico": {enlace("http://example。com/"), "error.ficha.enlace"},
		"punto codificado":  {enlace("http://example%E3%80%82com/"), "error.ficha.enlace"},
		"IP pública .local": {enlace("http://8.8.8.8.local/"), "error.ficha.enlace"},
		"solo dígitos .lan": {enlace("http://12345.lan/"), "error.ficha.enlace"},
		"ñ en el nombre":    {enlace("http://cámara.local/"), "error.ficha.enlace"},
		"https ideográfico": {enlace("https://example。com/"), "error.ficha.enlace"},
		"https codificado":  {enlace("https://example%E3%80%82com/"), "error.ficha.enlace"},
		"varios .local":     {enlace("http://a.b.local/"), "error.ficha.enlace"},
	} {
		var f Ficha
		err := x.f.aplicar(&f)
		if g := fallo.De(err); g == nil || g.Texto.Clave != x.clave {
			t.Errorf("%s: %v", n, err)
		}
	}
	for _, u := range []string{"https://ejemplo.invalid/a?b=c#d", "http://192.168.1.1/", "http://equipo.local:8080/x", "http://equipo/x", "http://router.lan", "https://[fd00::1]/", "http://10.0.0.1:8080/x", "http://nas-1.local/"} {
		var f Ficha
		if err := enlace(u).aplicar(&f); err != nil {
			t.Error(u, err)
		}
	}
}

func TestDiasDeGarantia(t *testing.T) {
	z, err := time.LoadLocation("Etc/GMT+6")
	if err != nil {
		t.Fatal(err)
	}
	ahora := time.Date(2026, 12, 2, 3, 0, 0, 0, time.UTC) // allá todavía es 1 de diciembre
	for g, q := range map[string]int{"2026-12-01": 0, "2026-12-25": 24, "2026-11-30": -1, "2027-12-01": 365} {
		if n := (Ficha{Garantia: g}).DiasDeGarantia(ahora, z); n == nil || *n != q {
			t.Error(g, n)
		}
	}
	if (Ficha{}).DiasDeGarantia(ahora, z) != nil {
		t.Error("sin fecha no hay días")
	}
}

// Lo del aparato se queda con el aparato.
func TestFichaAlReemplazar(t *testing.T) {
	v, _ := fichero(t)
	a := Actor{Quien: "admin"}
	e, err := v.Crear(t.Context(), a, Nuevo{Nombre: "AP", Tipo: "ap", MACs: &[]string{"00:00:5e:00:53:04"}, Ficha: FichaNueva{Serie: s("EJ4"), Garantia: s("2027-01-01"), SoftwareVersion: s("1"), Etiquetas: &[]string{"sala"}, Documentos: &[]Documento{{"t", "nota", "x"}}}})
	if err != nil {
		t.Fatal(err)
	}
	n, err := v.Reemplazar(t.Context(), a, e.ID, "00:00:5e:00:53:44", func(string) (Visto, bool) { return Visto{}, true })
	if err != nil || n.Serie+n.Garantia+n.SoftwareVersion != "" || len(n.Documentos) != 0 || len(n.Etiquetas) != 1 {
		t.Fatalf("%v %+v", err, n)
	}
	if x := v.Foto().Equipo(e.ID); x.Serie != "EJ4" || len(x.Documentos) != 1 {
		t.Errorf("%+v", x)
	}
}

func TestFichaDanada(t *testing.T) {
	v, b := fichero(t)
	e, err := v.Crear(t.Context(), Actor{Quien: "x"}, Nuevo{Nombre: "Uno", Tipo: "tv", Ficha: FichaNueva{Serie: s("1")}})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Tx(t.Context(), func(tx base.Consultor) error {
		_, err := tx.ExecContext(context.Background(), "UPDATE ajustes SET valor = '{' WHERE clave = ?", claveFicha+e.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := v.recargar(t.Context()); err != nil || v.Foto().Equipo(e.ID).Serie != "" {
		t.Error(err)
	}
}

func cuentaFichas(t *testing.T, b *base.Base) (n int) {
	t.Helper()
	if err := b.Lee().QueryRowContext(t.Context(), "SELECT COUNT(*) FROM ajustes WHERE clave LIKE 'ficha %'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func fichero(t *testing.T) (*Inventario, *base.Base) {
	t.Helper()
	v, _, _ := abrir(t)
	return v, v.b
}
