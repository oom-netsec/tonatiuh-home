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
var pending = []string{"connector.unknowns.", "connector.field.", "connector.secret.", "camera.test.", "error.camera.discover_limit", "import.warning.converted"} // importar.aviso.convertido: hasta que haya un formato 2. camara.prueba.<motivo> se arma con el motivo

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
				if l, es := n.(*ast.BasicLit); es && l.Kind == token.STRING {
					if s, _ := strconv.Unquote(l.Value); c[s].Data != nil || c[s].Text != nil {
						used[s] = true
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
						withKey[y] = true
					}
					reviewCall(t, set, c, x)
				}
				if p, es := f.X.(*ast.Ident); es && p.Name == "failed" && f.Sel.Name != "De" && !withKey[x] && !slices.ContainsFunc(servicesBetween, func(s string) bool { return strings.HasPrefix(filepath.ToSlash(rel), s) }) {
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

func reviewCall(t *testing.T, set *token.FileSet, c map[string]catalog.Entrance, x *ast.CallExpr) {
	l, es := x.Args[0].(*ast.BasicLit)
	if !es {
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
		if k, es := x.Args[i].(*ast.BasicLit); es {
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
		{t: texts.T("error.pin.missing"), good: true},
		{t: texts.T("no.exists"), good: false},
		{t: texts.T("error.pin.missing", "from", "más"), good: false},
		{t: texts.T("finding.outages.what", "n", 3), good: true},
		{t: texts.T("finding.outages.what", "n", "3"), good: false},
		{t: texts.T("finding.outages.what", "n", 3.5), good: false},
		{t: texts.T("finding.outages.what"), good: false},
		{t: texts.T("finding.mac_changed.what", "mac", "00:00:5e:00:53:01", "ip", "192.0.2.1"), good: true},
		{t: texts.T("finding.mac_changed.what", "mac", "x", "ip", "192.0.2.1"), good: false},
		{t: texts.T("finding.radio_off.reason_what", "reason", texts.T("radio.domain", "country", "MX", "domain", "-B")), good: true},
		{t: texts.T("finding.radio_off.reason_what", "reason", texts.T("radio.domain", "country", "MX")), good: false},
		{t: texts.T("incident.several.title", "ports", []texts.Port{{Port: "Gi0/9"}}), good: true},
		{t: texts.T("incident.several.title", "ports", []texts.Port(nil)), good: false},
		{t: texts.T("incident.change.why", "action", "bounce"), good: true},
		{t: texts.T("incident.change.why", "action", "otra"), good: false},
		{t: texts.T("location.seen_ago", "ago", -1), good: false},
	} {
		if err := catalog.Review(c.t); (err == nil) != c.good {
			t.Error(i, c.t, err)
		}
	}
	a := texts.Texts{}.Con("a", texts.T("error.pin.missing"))
	if b := a.Con("b", texts.T("error.pin.missing")); len(a) != 1 || len(b) != 2 {
		t.Error(a, b)
	}
}
