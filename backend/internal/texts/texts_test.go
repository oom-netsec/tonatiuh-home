package texts_test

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

	"tonatiuh/backend/internal/texts"
	"tonatiuh/backend/internal/texts/catalog"
)

// Solo lo oyen otros servicios, no una persona.
var servicesBetween = []string{"internal/signing/", "internal/live/", "internal/importer/"}

// pendientes de mandar: se quitan conforme se hacen. «conector.nosabe.», «conector.campo.» y «conector.secreto.» no son pendientes: la clave se arma con el id o el nombre (conector.TestCadaCampoYSecretoTieneEtiqueta las cubre)
// (servidor/conectores.go), y contrato.test.mjs comprueba que cada una tenga su conector y su texto.
var pending = []string{"conector.nosabe.", "conector.campo.", "conector.secreto.", "camara.prueba.", "error.camara.descubrir_tope", "importar.aviso.convertido"} // importar.aviso.convertido: hasta que haya un formato 2. camara.prueba.<motivo> se arma con el motivo

// Cada clave del código está en el catálogo con esos datos, cada error que ve una persona lleva la suya, y no hay claves de sobra.
func TestKeysOfCode(t *testing.T) {
	c, used := catalog.Read(), map[string]bool{}
	root := filepath.Join("..", "..")
	for _, dir := range []string{"internal", "cmd"} {
		if err := filepath.WalkDir(filepath.Join(root, dir), func(rpath string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(rpath, ".go") || strings.HasSuffix(rpath, "_test.go") || strings.HasSuffix(rpath, "api.gen.go") {
				return err
			}
			set := token.NewFileSet()
			a, err := parser.ParseFile(set, rpath, nil, 0)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, rpath)
			withKey := map[ast.Node]bool{} // fallo.X(…).T(…)
			ast.Inspect(a, func(n ast.Node) bool {
				if l, is := n.(*ast.BasicLit); is && l.Kind == token.STRING {
					if s, _ := strconv.Unquote(l.Value); c[s].Data != nil || c[s].Text != nil {
						used[s] = true
					}
				}
				x, is := n.(*ast.CallExpr)
				if !is {
					return true
				}
				f, is := x.Fun.(*ast.SelectorExpr)
				if !is {
					return true
				}
				if f.Sel.Name == "T" && len(x.Args) > 0 {
					if and, is := f.X.(*ast.CallExpr); is {
						withKey[and] = true
					}
					reviewCall(t, set, c, x)
				}
				if p, is := f.X.(*ast.Ident); is && p.Name == "fallo" && f.Sel.Name != "De" && !withKey[x] && !slices.ContainsFunc(servicesBetween, func(s string) bool { return strings.HasPrefix(filepath.ToSlash(rel), s) }) {
					t.Errorf("%s: fallo.%s sin clave", set.Position(x.Pos()), f.Sel.Name)
				}
				return true
			})
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(c)) {
		if !used[k] && !slices.ContainsFunc(pending, func(p string) bool { return strings.HasPrefix(k, p) }) {
			t.Errorf("%s: nadie la manda", k)
		}
	}
}

func reviewCall(t *testing.T, set *token.FileSet, c map[string]catalog.In, x *ast.CallExpr) {
	l, is := x.Args[0].(*ast.BasicLit)
	if !is {
		return
	}
	keyName, _ := strconv.Unquote(l.Value)
	e, there := c[keyName]
	if !there {
		t.Errorf("%s: %s no está en el catálogo", set.Position(x.Pos()), keyName)
		return
	}
	var data []string
	for i := 1; i < len(x.Args); i += 2 {
		if k, is := x.Args[i].(*ast.BasicLit); is {
			s, _ := strconv.Unquote(k.Value)
			data = append(data, s)
		}
	}
	slices.Sort(data)
	if w := slices.Sorted(maps.Keys(e.Data)); !slices.Equal(data, w) || len(x.Args)%2 == 0 {
		t.Errorf("%s: %s manda %v, el catálogo pide %v", set.Position(x.Pos()), keyName, data, w)
	}
}

func TestReview(t *testing.T) {
	for i, c := range []struct {
		t    texts.Text
		good bool
	}{
		{texts.T("error.pin.falta"), true},
		{texts.T("no.existe"), false},
		{texts.T("error.pin.falta", "de", "más"), false},
		{texts.T("hallazgo.caidas.que", "n", 3), true},
		{texts.T("hallazgo.caidas.que", "n", "3"), false},
		{texts.T("hallazgo.caidas.que", "n", 3.5), false},
		{texts.T("hallazgo.caidas.que"), false},
		{texts.T("hallazgo.mac_cambiada.que", "mac", "00:00:5e:00:53:01", "ip", "192.0.2.1"), true},
		{texts.T("hallazgo.mac_cambiada.que", "mac", "x", "ip", "192.0.2.1"), false},
		{texts.T("hallazgo.radio_apagada.motivo_que", "motivo", texts.T("radio.dominio", "pais", "MX", "dominio", "-B")), true},
		{texts.T("hallazgo.radio_apagada.motivo_que", "motivo", texts.T("radio.dominio", "pais", "MX")), false},
		{texts.T("incidente.varios.titulo", "puertos", []texts.Port{{Port: "Gi0/9"}}), true},
		{texts.T("incidente.varios.titulo", "puertos", []texts.Port(nil)), false},
		{texts.T("incidente.cambio.porque", "accion", "bounce"), true},
		{texts.T("incidente.cambio.porque", "accion", "otra"), false},
		{texts.T("lugar.visto_hace", "hace", -1), false},
	} {
		if err := catalog.Review(c.t); (err == nil) != c.good {
			t.Error(i, c.t, err)
		}
	}
	a := texts.Texts{}.With("a", texts.T("error.pin.falta"))
	if b := a.With("b", texts.T("error.pin.falta")); len(a) != 1 || len(b) != 2 {
		t.Error(a, b)
	}
}
