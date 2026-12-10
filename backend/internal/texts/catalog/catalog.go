// Package catalog checks in tests that every text is in contract/texts (the keys and data types in es.yaml, the canonical English in
// en.yaml) and that its data match their types. The services do not use it.
package catalog

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"go.yaml.in/yaml/v4"

	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/texts"
)

// Entrance is a catalog entry: its typed data and the English sentence, or {one, other}.
type Entrance struct {
	Data map[string]string `yaml:"data"`
	Text any               `yaml:"text"`
}

// Read reads contract/texts: the data types from es.yaml (they live there until phase 2) and the text from en.yaml, the canonical one.
var Read = sync.OnceValue(func() map[string]Entrance {
	dir := "contract/texts" // tests run in their package's folder
	for i := 0; i < 8; i++ {
		if _, err := os.Stat(dir); err == nil {
			break
		}
		dir = filepath.Join("..", dir)
	}
	r, en := map[string]Entrance{}, map[string]any{}
	d, err := os.ReadFile(filepath.Join(dir, "es.yaml"))
	if err == nil {
		err = yaml.Unmarshal(d, &r)
	}
	if err == nil {
		d, err = os.ReadFile(filepath.Join(dir, "en.yaml"))
	}
	if err == nil {
		err = yaml.Unmarshal(d, &en)
	}
	if err != nil {
		panic(err)
	}
	for k, e := range r {
		e.Text = en[k]
		r[k] = e
	}
	return r
})

// Watch checks every text built from now on; a bad one stops the test.
func Watch() {
	texts.Watchman = func(t texts.Text) {
		if err := Review(t); err != nil {
			panic(err)
		}
	}
}

var shapes = map[string]*regexp.Regexp{"mac": regexp.MustCompile(`^[0-9a-f]{2}(:[0-9a-f]{2}){5}$`), "ip": regexp.MustCompile(`^\d{1,3}(\.\d{1,3}){3}$`),
	"port": regexp.MustCompile(`^Gi\d+/\d+$`), "field": regexp.MustCompile(`^[\w.-]+$`)}

// Review checks a text as it goes out in JSON.
func Review(t texts.Text) error {
	d, err := json.Marshal(t)
	if err != nil {
		return err
	}
	var x struct {
		Key  string                     `json:"key"`
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(d, &x); err != nil {
		return err
	}
	e, there := Read()[x.Key]
	if !there {
		return fmt.Errorf("%s is not in the catalog", x.Key)
	}
	if len(x.Data) != len(e.Data) {
		return fmt.Errorf("%s: data %s, the catalog asks for %v", x.Key, d, e.Data)
	}
	for k, typ := range e.Data {
		v, there := x.Data[k]
		if !there || !passes(typ, v) {
			return fmt.Errorf("%s: %s is not %s: %s", x.Key, k, typ, v)
		}
	}
	return nil
}

func how[T any](v json.RawMessage) (x T, ok bool) {
	ok = string(v) != "null" && json.Unmarshal(v, &x) == nil
	return
}

func passes(typ string, v json.RawMessage) bool {
	switch typ {
	case "integer":
		_, ok := how[int64](v)
		return ok
	case "seconds":
		n, ok := how[int64](v)
		return ok && n >= 0
	case "moment":
		_, ok := how[time.Time](v)
		return ok
	case "strings":
		_, ok := how[[]string](v)
		return ok
	case "ports":
		l, ok := how[[]texts.Port](v)
		return ok && !slices.ContainsFunc(l, func(p texts.Port) bool { return !shapes["port"].MatchString(p.Port) })
	case "pairs":
		_, ok := how[[]texts.Pair](v)
		return ok
	case "text":
		t, ok := how[texts.Text](v)
		return ok && Review(t) == nil
	}
	s, ok := how[string](v)
	switch f := shapes[typ]; {
	case f != nil:
		return ok && f.MatchString(s)
	case typ == "action":
		return ok && slices.Contains(orders.Actions, s)
	}
	return ok && typ == "string"
}

// Says reports whether the English text is what the server builds, so a wrong key or datum shows. What the interface writes its own way
// (durations, moments, pairs) matches however it comes, and in a plural both forms match: the server's own text does not tell «1 times» apart.
func Says(es string, l ...texts.Text) bool {
	var r []string
	for _, t := range l {
		r = append(r, pattern(t))
	}
	return regexp.MustCompile("^" + strings.Join(r, " ") + "$").MatchString(es)
}

var gap = regexp.MustCompile(`\\\{\w+\\\}`) // already escaped

func pattern(t texts.Text) string {
	d, _ := json.Marshal(t)
	var x struct {
		Key  string                     `json:"key"`
		Data map[string]json.RawMessage `json:"data"`
	}
	_ = json.Unmarshal(d, &x)
	e := Read()[x.Key]
	one := func(m any) string {
		s, _ := m.(string)
		return gap.ReplaceAllStringFunc(regexp.QuoteMeta(s), func(h string) string { k := h[2 : len(h)-2]; return value(e.Data[k], x.Data[k]) })
	}
	if m, plural := e.Text.(map[string]any); plural {
		return "(?:" + one(m["one"]) + "|" + one(m["other"]) + ")"
	}
	return one(e.Text)
}

func value(typ string, v json.RawMessage) string {
	var l []string
	switch typ {
	case "integer":
		return string(v)
	case "seconds", "moment", "pairs":
		return ".+"
	case "text":
		t, _ := how[texts.Text](v)
		return pattern(t)
	case "strings":
		l, _ = how[[]string](v)
		for i := range l {
			l[i] = regexp.QuoteMeta(l[i])
		}
		return strings.Join(l, "(?:, | · )")
	case "ports":
		p, _ := how[[]texts.Port](v)
		for _, x := range p {
			if x.Description != nil {
				x.Port = *x.Description + " (" + x.Port + ")"
			}
			l = append(l, x.Port)
		}
	case "action":
		s, _ := how[string](v)
		l = []string{orders.Name(s)}
	default:
		s, _ := how[string](v)
		l = []string{s}
	}
	return regexp.QuoteMeta(strings.Join(l, ", "))
}

// Same checks that each field of the texts says the same as the field. «why.0» and «why.1» are read one after the other.
func Same(t texts.Texts, fields map[string]string) error {
	for k, es := range fields {
		l := []texts.Text{}
		if x, there := t[k]; there {
			l = append(l, x)
		}
		for i := 0; ; i++ {
			x, there := t[fmt.Sprint(k, ".", i)]
			if !there {
				break
			}
			l = append(l, x)
		}
		if len(l) == 0 || !Says(es, l...) {
			return fmt.Errorf("%s: %q and %+v", k, es, l)
		}
	}
	return nil
}
