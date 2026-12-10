// Package conector es la lista cerrada de conectores (contrato/conectores.yaml): qué lee, descubre y escribe cada uno, su configuración, sus topes y lo que no sabe.
// El código de cada uno sigue en su paquete; aquí está lo que todos declaran.
package connector

import (
	_ "embed"
	"fmt"
	"strings"

	"go.yaml.in/yaml/v4"
)

//go:embed connectors.yaml
var raw []byte // copia de contrato/conectores.yaml; generar.sh la pone y CI la compara

// Reconoce un modelo, y cómo.
type Recognizes struct {
	Brand string `yaml:"brand"`
	Model string `yaml:"model"`
	How   string `yaml:"how"`
}

// Tope de un conector.
type Limit struct {
	ReadingKb int `yaml:"readingKb"`
	MinS      int `yaml:"minIntervalS"`
}

// Ficha de un conector.
type Token struct {
	ID            string
	Version       string                       `yaml:"version"`
	Sources       []string                     `yaml:"sources"`
	Discovers     []string                     `yaml:"discovers"`
	Writes        []string                     `yaml:"writes"`
	Recognizes    []Recognizes                 `yaml:"recognizes"`
	Configuration map[string]map[string]string `yaml:"configuration"` // por servicio: campo → tipo («?» al final = opcional)
	Secrets       map[string][]string          `yaml:"secrets"`       // por servicio («?» al final = opcional)
	Limit         Limit                        `yaml:"limit"`
	NotKnows      []string                     `yaml:"unknowns"`
	order         []string                     // campos de leer en el orden del archivo
}

var list = load()

func load() []Token {
	var d struct {
		Connectors yaml.Node `yaml:"connectors"`
	}
	if err := yaml.Unmarshal(raw, &d); err != nil {
		panic(err)
	}
	n := d.Connectors.Content
	r := make([]Token, 0, len(n)/2)
	for i := 0; i+1 < len(n); i += 2 {
		f := Token{ID: n[i].Value}
		if err := n[i+1].Decode(&f); err != nil {
			panic(fmt.Sprintf("conectores.yaml, %s: %v", f.ID, err))
		}
		f.order = readFields(n[i+1])
		r = append(r, f)
	}
	return r
}

// camposDeLeer en el orden del archivo (un mapa de Go lo pierde, y falta los nombra en ese orden).
func readFields(n *yaml.Node) []string {
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value != "configuration" {
			continue
		}
		c := n.Content[i+1].Content
		for j := 0; j+1 < len(c); j += 2 {
			if c[j].Value == "collector" {
				var r []string
				for k := 0; k+1 < len(c[j+1].Content); k += 2 {
					r = append(r, c[j+1].Content[k].Value)
				}
				return r
			}
		}
	}
	return nil
}

// Lista de conectores, en el orden del contrato.
func List() []Token { return list }

// De un id.
func From(id string) (Token, bool) {
	for _, f := range list {
		if f.ID == id {
			return f, true
		}
	}
	return Token{}, false
}

// DeFuente: qué conectores llenan esa fuente.
func FromSource(source string) []string {
	var r []string
	for _, f := range list {
		for _, x := range f.Sources {
			if x == source {
				r = append(r, f.ID)
			}
		}
	}
	return r
}

// Falta: lo requerido para leer que no está en cfg (recolector.json como mapa) ni en los secretos (los que tienen valor). Solo nombres.
func (f Token) Missing(cfg map[string]any, secrets map[string]bool) []string {
	var r []string
	for _, c := range f.order {
		if !strings.HasSuffix(f.Configuration["collector"][c], "?") && empty(search(cfg, c)) {
			r = append(r, c)
		}
	}
	for _, s := range f.Secrets["collector"] {
		if !strings.HasSuffix(s, "?") && !secrets[s] {
			r = append(r, s)
		}
	}
	return r
}

// Requeridos para leer: los campos y secretos sin «?», en el orden del archivo.
func (f Token) Required() []string { return f.Missing(nil, nil) }

func search(cfg map[string]any, rpath string) any {
	var x any = cfg
	for _, p := range strings.Split(rpath, ".") {
		m, ok := x.(map[string]any)
		if !ok {
			return nil
		}
		x = m[p]
	}
	return x
}

func empty(x any) bool {
	switch v := x.(type) {
	case nil:
		return true
	case string:
		return v == ""
	case bool:
		return !v
	case []any:
		return len(v) == 0
	case map[string]any:
		return len(v) == 0
	}
	return false
}
