package textos_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"tonatiuh/backend/internal/textos"
	"tonatiuh/backend/internal/textos/catalogo"
)

// Solo lo oyen otros servicios, no una persona.
var entreServicios = []string{"internal/firma/", "internal/vivo/", "internal/importador/"}

// pendientes de mandar: se quitan conforme se hacen. «conector.nosabe.», «conector.campo.» y «conector.secreto.» no son pendientes: la clave se arma con el id o el nombre (conector.TestCadaCampoYSecretoTieneEtiqueta las cubre)
// (servidor/conectores.go), y contrato.test.mjs comprueba que cada una tenga su conector y su texto.
var pendientes = []string{"conector.nosabe.", "conector.campo.", "conector.secreto.", "camara.prueba.", "error.camara.descubrir_tope", "importar.aviso.convertido"} // importar.aviso.convertido: hasta que haya un formato 2. camara.prueba.<motivo> se arma con el motivo

// Cada clave del código está en el catálogo con esos datos, cada error que ve una persona lleva la suya, y no hay claves de sobra.
func TestClavesDelCodigo(t *testing.T) {
	c, usadas := catalogo.Leer(), map[string]bool{}
	raiz := filepath.Join("..", "..")
	for _, dir := range []string{"internal", "cmd"} {
		if err := filepath.WalkDir(filepath.Join(raiz, dir), func(ruta string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(ruta, ".go") || strings.HasSuffix(ruta, "_test.go") || strings.HasSuffix(ruta, "api.gen.go") {
				return err
			}
			conjunto := token.NewFileSet()
			a, err := parser.ParseFile(conjunto, ruta, nil, 0)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(raiz, ruta)
			conClave := map[ast.Node]bool{} // fallo.X(…).T(…)
			ast.Inspect(a, func(n ast.Node) bool {
				if l, es := n.(*ast.BasicLit); es && l.Kind == token.STRING {
					if s, _ := strconv.Unquote(l.Value); c[s].Datos != nil || c[s].Texto != nil {
						usadas[s] = true
					}
				}
				x, es := n.(*ast.CallExpr)
				if !es {
					return true
				}
				f, es := x.Fun.(*ast.SelectorExpr)
				if !es {
					return true
				}
				if f.Sel.Name == "T" && len(x.Args) > 0 {
					if y, es := f.X.(*ast.CallExpr); es {
						conClave[y] = true
					}
					revisarLlamada(t, conjunto, c, x)
				}
				if p, es := f.X.(*ast.Ident); es && p.Name == "fallo" && f.Sel.Name != "De" && !conClave[x] && !slices.ContainsFunc(entreServicios, func(s string) bool { return strings.HasPrefix(filepath.ToSlash(rel), s) }) {
					t.Errorf("%s: fallo.%s sin clave", conjunto.Position(x.Pos()), f.Sel.Name)
				}
				return true
			})
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(c)) {
		if !usadas[k] && !slices.ContainsFunc(pendientes, func(p string) bool { return strings.HasPrefix(k, p) }) {
			t.Errorf("%s: nadie la manda", k)
		}
	}
}

func revisarLlamada(t *testing.T, conjunto *token.FileSet, c map[string]catalogo.Entrada, x *ast.CallExpr) {
	l, es := x.Args[0].(*ast.BasicLit)
	if !es {
		return
	}
	clave, _ := strconv.Unquote(l.Value)
	e, hay := c[clave]
	if !hay {
		t.Errorf("%s: %s no está en el catálogo", conjunto.Position(x.Pos()), clave)
		return
	}
	var datos []string
	for i := 1; i < len(x.Args); i += 2 {
		if k, es := x.Args[i].(*ast.BasicLit); es {
			s, _ := strconv.Unquote(k.Value)
			datos = append(datos, s)
		}
	}
	slices.Sort(datos)
	if w := slices.Sorted(maps.Keys(e.Datos)); !slices.Equal(datos, w) || len(x.Args)%2 == 0 {
		t.Errorf("%s: %s manda %v, el catálogo pide %v", conjunto.Position(x.Pos()), clave, datos, w)
	}
}

func TestRevisar(t *testing.T) {
	for i, c := range []struct {
		t    textos.Texto
		bien bool
	}{
		{textos.T("error.pin.falta"), true},
		{textos.T("no.existe"), false},
		{textos.T("error.pin.falta", "de", "más"), false},
		{textos.T("hallazgo.caidas.que", "n", 3), true},
		{textos.T("hallazgo.caidas.que", "n", "3"), false},
		{textos.T("hallazgo.caidas.que", "n", 3.5), false},
		{textos.T("hallazgo.caidas.que"), false},
		{textos.T("hallazgo.mac_cambiada.que", "mac", "00:00:5e:00:53:01", "ip", "192.0.2.1"), true},
		{textos.T("hallazgo.mac_cambiada.que", "mac", "x", "ip", "192.0.2.1"), false},
		{textos.T("hallazgo.radio_apagada.motivo_que", "motivo", textos.T("radio.dominio", "pais", "MX", "dominio", "-B")), true},
		{textos.T("hallazgo.radio_apagada.motivo_que", "motivo", textos.T("radio.dominio", "pais", "MX")), false},
		{textos.T("incidente.varios.titulo", "puertos", []textos.Puerto{{Puerto: "Gi0/9"}}), true},
		{textos.T("incidente.varios.titulo", "puertos", []textos.Puerto(nil)), false},
		{textos.T("incidente.cambio.porque", "accion", "bounce"), true},
		{textos.T("incidente.cambio.porque", "accion", "otra"), false},
		{textos.T("lugar.visto_hace", "hace", -1), false},
	} {
		if err := catalogo.Revisar(c.t); (err == nil) != c.bien {
			t.Error(i, c.t, err)
		}
	}
	a := textos.Textos{}.Con("a", textos.T("error.pin.falta"))
	if b := a.Con("b", textos.T("error.pin.falta")); len(a) != 1 || len(b) != 2 {
		t.Error(a, b)
	}
}
