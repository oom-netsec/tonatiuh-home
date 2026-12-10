// Package catalogo comprueba en las pruebas que cada texto está en contrato/textos/es.yaml y que sus datos cumplen su tipo. Los servicios no lo usan.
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

// Entrada del catálogo: sus datos con tipo y la frase, o {one, other}.
type Entrance struct {
	Data map[string]string `yaml:"data"`
	Text any               `yaml:"text"`
}

// Leer contrato/textos/es.yaml.
var Read = sync.OnceValue(func() map[string]Entrance {
	rpath := "contract/texts/es.yaml" // las pruebas corren en la carpeta de su paquete
	for i := 0; i < 8; i++ {
		if _, err := os.Stat(rpath); err == nil {
			break
		}
		rpath = filepath.Join("..", rpath)
	}
	d, err := os.ReadFile(rpath)
	r := map[string]Entrance{}
	if err == nil {
		err = yaml.Unmarshal(d, &r)
	}
	if err != nil {
		panic(err)
	}
	return r
})

// Vigilar cada texto que se arme desde ahora; uno malo detiene la prueba.
func Watch() {
	texts.Watchman = func(t texts.Text) {
		if err := Review(t); err != nil {
			panic(err)
		}
	}
}

var shapes = map[string]*regexp.Regexp{"mac": regexp.MustCompile(`^[0-9a-f]{2}(:[0-9a-f]{2}){5}$`), "ip": regexp.MustCompile(`^\d{1,3}(\.\d{1,3}){3}$`),
	"port": regexp.MustCompile(`^Gi\d+/\d+$`), "field": regexp.MustCompile(`^[\w.-]+$`)}

// Revisar un texto tal como sale en JSON.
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
		return fmt.Errorf("%s no está en el catálogo", x.Key)
	}
	if len(x.Data) != len(e.Data) {
		return fmt.Errorf("%s: datos %s, el catálogo pide %v", x.Key, d, e.Data)
	}
	for k, typ := range e.Data {
		v, there := x.Data[k]
		if !there || !passes(typ, v) {
			return fmt.Errorf("%s: %s no es %s: %s", x.Key, k, typ, v)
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
	case "chains":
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

// Dice: el texto, en español, es lo que arma el servidor; así una clave o un dato equivocados se notan. Lo que escribe la interfaz a su modo (duraciones,
// momentos, pares) vale como venga, y en un plural valen las dos formas: el español de hoy no distingue «1 veces».
func Says(es string, l ...texts.Text) bool {
	var r []string
	for _, t := range l {
		r = append(r, pattern(t))
	}
	return regexp.MustCompile("^" + strings.Join(r, " ") + "$").MatchString(es)
}

var gap = regexp.MustCompile(`\\\{\w+\\\}`) // ya escapado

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
	case "chains":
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

// Mismos: cada campo de los textos dice lo mismo que el campo. «porque.0» y «porque.1» se leen seguidos.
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
			return fmt.Errorf("%s: %q y %+v", k, es, l)
		}
	}
	return nil
}
