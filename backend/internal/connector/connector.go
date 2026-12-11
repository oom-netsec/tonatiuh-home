// Package connector is the closed list of connectors (contract/connectors.yaml): what each one reads, discovers and writes, its configuration, its limits and what it doesn't know.
// Each one's code stays in its package; here is what they all declare.
package connector

import (
	_ "embed"
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"
)

//go:embed connectors.yaml
var raw []byte // copy of contract/connectors.yaml; generate.sh puts it here and CI compares it

// Recognizes a model, and how.
type Recognizes struct {
	Brand string `yaml:"brand"`
	Model string `yaml:"model"`
	How   string `yaml:"how"`
}

// Limit of a connector.
type Limit struct {
	ReadingKb int `yaml:"readingKb"`
	MinS      int `yaml:"minIntervalS"`
}

// Items of a list field: each element's fields and the secrets it carries (named with {KEY}).
type Items struct {
	Fields  []ItemField  `yaml:"fields"`
	Secrets []ItemSecret `yaml:"secrets"`
}

// ItemField: type key, ip, port or choice (one of Choices; Default when missing). When: asked only if others have those values.
type ItemField struct {
	Name     string            `yaml:"name"`
	Type     string            `yaml:"type"`
	Optional bool              `yaml:"optional"`
	Choices  []string          `yaml:"choices"`
	Default  string            `yaml:"default"`
	When     map[string]string `yaml:"when"`
}

// ItemSecret: its name with {KEY}; When as in ItemField.
type ItemSecret struct {
	Name string            `yaml:"name"`
	When map[string]string `yaml:"when"`
}

// Token of a connector.
type Token struct {
	ID            string
	Version       string                       `yaml:"version"`
	Sources       []string                     `yaml:"sources"`
	Discovers     []string                     `yaml:"discovers"`
	Writes        []string                     `yaml:"writes"`
	Recognizes    []Recognizes                 `yaml:"recognizes"`
	Configuration map[string]map[string]string `yaml:"configuration"` // per service: field → type («?» at the end = optional)
	Secrets       map[string][]string          `yaml:"secrets"`       // per service («?» at the end = optional)
	Limit         Limit                        `yaml:"limit"`
	NotKnows      []string                     `yaml:"unknowns"`
	Items         map[string]Items             `yaml:"items"` // per list field: what each element holds
	order         []string                     // reading fields in file order
}

var list, reservedKeys = load(), loadReserved()

// ReservedKeys: the contract's (reservedKeys).
func ReservedKeys() []string { return slices.Clone(reservedKeys) }

func loadReserved() []string {
	var d struct {
		Reserved []string `yaml:"reservedKeys"`
	}
	if err := yaml.Unmarshal(raw, &d); err != nil || len(d.Reserved) == 0 {
		panic(fmt.Sprintf("connectors.yaml: reservedKeys: %v", err))
	}
	return d.Reserved
}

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
			panic(fmt.Sprintf("connectors.yaml, %s: %v", f.ID, err))
		}
		f.order = readFields(n[i+1])
		r = append(r, f)
	}
	return r
}

// readFields in file order (a Go map loses it, and Missing names them in that order).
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

// List of connectors, in contract order.
func List() []Token { return list }

// From an id.
func From(id string) (Token, bool) {
	for _, f := range list {
		if f.ID == id {
			return f, true
		}
	}
	return Token{}, false
}

// FromSource: which connectors fill that source.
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

// Missing: what is required to read and is not in cfg (collector.json as a map) nor in the secrets (those with a value). Names only.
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

// Required to read: the fields and secrets without «?», in file order.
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
