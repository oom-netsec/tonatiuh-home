// Package catalogo comprueba en las pruebas que cada texto está en contrato/textos/es.yaml y que sus datos cumplen su tipo. Los servicios no lo usan.
package catalogo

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

	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/textos"
)

// Entrada del catálogo: sus datos con tipo y la frase, o {one, other}.
type Entrada struct {
	Datos map[string]string `yaml:"datos"`
	Texto any               `yaml:"texto"`
}

// Leer contrato/textos/es.yaml.
var Leer = sync.OnceValue(func() map[string]Entrada {
	ruta := "contrato/textos/es.yaml" // las pruebas corren en la carpeta de su paquete
	for i := 0; i < 8; i++ {
		if _, err := os.Stat(ruta); err == nil {
			break
		}
		ruta = filepath.Join("..", ruta)
	}
	d, err := os.ReadFile(ruta)
	r := map[string]Entrada{}
	if err == nil {
		err = yaml.Unmarshal(d, &r)
	}
	if err != nil {
		panic(err)
	}
	return r
})

// Vigilar cada texto que se arme desde ahora; uno malo detiene la prueba.
func Vigilar() {
	textos.Vigia = func(t textos.Texto) {
		if err := Revisar(t); err != nil {
			panic(err)
		}
	}
}

var formas = map[string]*regexp.Regexp{"mac": regexp.MustCompile(`^[0-9a-f]{2}(:[0-9a-f]{2}){5}$`), "ip": regexp.MustCompile(`^\d{1,3}(\.\d{1,3}){3}$`),
	"puerto": regexp.MustCompile(`^Gi\d+/\d+$`), "campo": regexp.MustCompile(`^[\w.-]+$`)}

// Revisar un texto tal como sale en JSON.
func Revisar(t textos.Texto) error {
	d, err := json.Marshal(t)
	if err != nil {
		return err
	}
	var x struct {
		Clave string
		Datos map[string]json.RawMessage
	}
	if err := json.Unmarshal(d, &x); err != nil {
		return err
	}
	e, hay := Leer()[x.Clave]
	if !hay {
		return fmt.Errorf("%s no está en el catálogo", x.Clave)
	}
	if len(x.Datos) != len(e.Datos) {
		return fmt.Errorf("%s: datos %s, el catálogo pide %v", x.Clave, d, e.Datos)
	}
	for k, tipo := range e.Datos {
		v, hay := x.Datos[k]
		if !hay || !cumple(tipo, v) {
			return fmt.Errorf("%s: %s no es %s: %s", x.Clave, k, tipo, v)
		}
	}
	return nil
}

func como[T any](v json.RawMessage) (x T, ok bool) {
	ok = string(v) != "null" && json.Unmarshal(v, &x) == nil
	return
}

func cumple(tipo string, v json.RawMessage) bool {
	switch tipo {
	case "entero":
		_, ok := como[int64](v)
		return ok
	case "segundos":
		n, ok := como[int64](v)
		return ok && n >= 0
	case "momento":
		_, ok := como[time.Time](v)
		return ok
	case "cadenas":
		_, ok := como[[]string](v)
		return ok
	case "puertos":
		l, ok := como[[]textos.Puerto](v)
		return ok && !slices.ContainsFunc(l, func(p textos.Puerto) bool { return !formas["puerto"].MatchString(p.Puerto) })
	case "pares":
		_, ok := como[[]textos.Par](v)
		return ok
	case "texto":
		t, ok := como[textos.Texto](v)
		return ok && Revisar(t) == nil
	}
	s, ok := como[string](v)
	switch f := formas[tipo]; {
	case f != nil:
		return ok && f.MatchString(s)
	case tipo == "accion":
		return ok && slices.Contains(ordenes.Acciones, s)
	}
	return ok && tipo == "cadena"
}

// Dice: el texto, en español, es lo que arma el servidor; así una clave o un dato equivocados se notan. Lo que escribe la interfaz a su modo (duraciones,
// momentos, pares) vale como venga, y en un plural valen las dos formas: el español de hoy no distingue «1 veces».
func Dice(es string, l ...textos.Texto) bool {
	var r []string
	for _, t := range l {
		r = append(r, patron(t))
	}
	return regexp.MustCompile("^" + strings.Join(r, " ") + "$").MatchString(es)
}

var hueco = regexp.MustCompile(`\\\{\w+\\\}`) // ya escapado

func patron(t textos.Texto) string {
	d, _ := json.Marshal(t)
	var x struct {
		Clave string
		Datos map[string]json.RawMessage
	}
	_ = json.Unmarshal(d, &x)
	e := Leer()[x.Clave]
	una := func(m any) string {
		s, _ := m.(string)
		return hueco.ReplaceAllStringFunc(regexp.QuoteMeta(s), func(h string) string { k := h[2 : len(h)-2]; return valor(e.Datos[k], x.Datos[k]) })
	}
	if m, plural := e.Texto.(map[string]any); plural {
		return "(?:" + una(m["one"]) + "|" + una(m["other"]) + ")"
	}
	return una(e.Texto)
}

func valor(tipo string, v json.RawMessage) string {
	var l []string
	switch tipo {
	case "entero":
		return string(v)
	case "segundos", "momento", "pares":
		return ".+"
	case "texto":
		t, _ := como[textos.Texto](v)
		return patron(t)
	case "cadenas":
		l, _ = como[[]string](v)
		for i := range l {
			l[i] = regexp.QuoteMeta(l[i])
		}
		return strings.Join(l, "(?:, | · )")
	case "puertos":
		p, _ := como[[]textos.Puerto](v)
		for _, x := range p {
			if x.Descripcion != nil {
				x.Puerto = *x.Descripcion + " (" + x.Puerto + ")"
			}
			l = append(l, x.Puerto)
		}
	case "accion":
		s, _ := como[string](v)
		l = []string{ordenes.Nombre(s)}
	default:
		s, _ := como[string](v)
		l = []string{s}
	}
	return regexp.QuoteMeta(strings.Join(l, ", "))
}

// Mismos: cada campo de los textos dice lo mismo que el campo. «porque.0» y «porque.1» se leen seguidos.
func Mismos(t textos.Textos, campos map[string]string) error {
	for k, es := range campos {
		l := []textos.Texto{}
		if x, hay := t[k]; hay {
			l = append(l, x)
		}
		for i := 0; ; i++ {
			x, hay := t[fmt.Sprint(k, ".", i)]
			if !hay {
				break
			}
			l = append(l, x)
		}
		if len(l) == 0 || !Dice(es, l...) {
			return fmt.Errorf("%s: %q y %+v", k, es, l)
		}
	}
	return nil
}
