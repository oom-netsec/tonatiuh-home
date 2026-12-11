package texts_test

import (
	"fmt"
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

// Only other services hear these, not a person.
var servicesBetween = []string{"internal/signing/", "internal/live/", "internal/importer/"}

// pending: keys not sent yet; removed as they are done. «connector.unknowns.», «connector.field.» and «connector.secret.» are not pending: the key is built
// from the id or the name (connector.TestEveryFieldAndSecretHasLabel covers them; device.* devices.TestCatalogFollowsTheContract) (server/connectors.go), and contrato.test.mjs checks that each has its connector and its text.
var pending = []string{"device.", "switch.unknown.", "network.unknown.", "connector.unknowns.", "connector.field.", "connector.secret.", "camera.test.", "error.camera.discover_limit", "import.warning.converted"} // import.warning.converted: until there is a format 2. camera.test.<reason> is built from the reason

// Every key in the code is in the catalog with those data, every error a person sees carries its own, and there are no spare keys.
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
			withKey := map[ast.Node]bool{} // fault.X(…).T(…)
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
				if p, es := f.X.(*ast.Ident); es && p.Name == "fault" && f.Sel.Name != "From" && !withKey[x] && !slices.ContainsFunc(servicesBetween, func(s string) bool { return strings.HasPrefix(filepath.ToSlash(rel), s) }) {
					t.Errorf("%s: fault.%s without a key", set.Position(x.Pos()), f.Sel.Name)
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
			t.Errorf("%s: nobody sends it", k)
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
		t.Errorf("%s: %s is not in the catalog", set.Position(x.Pos()), keyName)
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
		t.Errorf("%s: %s sends %v, the catalog asks for %v", set.Position(x.Pos()), keyName, data, w)
	}
}

func TestReview(t *testing.T) {
	for i, c := range []struct {
		t    texts.Text
		good bool
	}{
		{t: texts.T("error.pin.missing"), good: true},
		{t: texts.T("no.exists"), good: false},
		{t: texts.T("error.pin.missing", "from", "more"), good: false},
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
		{t: texts.T("incident.change.why", "action", "other"), good: false},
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

// English uses English quotes: «» belong to the Spanish translation (the contract test says the same; this one runs in backend CI).
func TestEnglishHasNoGuillemets(t *testing.T) {
	for k, e := range catalog.Read() {
		if s := fmt.Sprint(e.Text); strings.ContainsAny(s, "«»") {
			t.Errorf("%s: %s", k, s)
		}
	}
}
