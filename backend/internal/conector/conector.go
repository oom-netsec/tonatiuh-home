// Package conector es la lista cerrada de conectores (contrato/conectores.yaml): qué lee, descubre y escribe cada uno, su configuración, sus topes y lo que no sabe.
// El código de cada uno sigue en su paquete; aquí está lo que todos declaran.
package conector

import (
	_ "embed"
	"fmt"
	"strings"

	"go.yaml.in/yaml/v4"
)

//go:embed conectores.yaml
var crudo []byte // copia de contrato/conectores.yaml; generar.sh la pone y CI la compara

// Reconoce un modelo, y cómo.
type Reconoce struct {
	Marca  string `yaml:"marca"`
	Modelo string `yaml:"modelo"`
	Como   string `yaml:"como"`
}

// Tope de un conector.
type Tope struct {
	LecturaKb int `yaml:"lecturaKb"`
	MinimoS   int `yaml:"minimoS"`
}

// Ficha de un conector.
type Ficha struct {
	ID            string
	Version       string                       `yaml:"version"`
	Fuentes       []string                     `yaml:"fuentes"`
	Descubre      []string                     `yaml:"descubre"`
	Escribe       []string                     `yaml:"escribe"`
	Reconoce      []Reconoce                   `yaml:"reconoce"`
	Configuracion map[string]map[string]string `yaml:"configuracion"` // por servicio: campo → tipo («?» al final = opcional)
	Secretos      map[string][]string          `yaml:"secretos"`      // por servicio («?» al final = opcional)
	Tope          Tope                         `yaml:"tope"`
	NoSabe        []string                     `yaml:"noSabe"`
	orden         []string                     // campos de leer en el orden del archivo
}

var lista = cargar()

func cargar() []Ficha {
	var d struct {
		Conectores yaml.Node `yaml:"conectores"`
	}
	if err := yaml.Unmarshal(crudo, &d); err != nil {
		panic(err)
	}
	n := d.Conectores.Content
	r := make([]Ficha, 0, len(n)/2)
	for i := 0; i+1 < len(n); i += 2 {
		f := Ficha{ID: n[i].Value}
		if err := n[i+1].Decode(&f); err != nil {
			panic(fmt.Sprintf("conectores.yaml, %s: %v", f.ID, err))
		}
		f.orden = camposDeLeer(n[i+1])
		r = append(r, f)
	}
	return r
}

// camposDeLeer en el orden del archivo (un mapa de Go lo pierde, y falta los nombra en ese orden).
func camposDeLeer(n *yaml.Node) []string {
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value != "configuracion" {
			continue
		}
		c := n.Content[i+1].Content
		for j := 0; j+1 < len(c); j += 2 {
			if c[j].Value == "recolector" {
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
func Lista() []Ficha { return lista }

// De un id.
func De(id string) (Ficha, bool) {
	for _, f := range lista {
		if f.ID == id {
			return f, true
		}
	}
	return Ficha{}, false
}

// DeFuente: qué conectores llenan esa fuente.
func DeFuente(fuente string) []string {
	var r []string
	for _, f := range lista {
		for _, x := range f.Fuentes {
			if x == fuente {
				r = append(r, f.ID)
			}
		}
	}
	return r
}

// Falta: lo requerido para leer que no está en cfg (recolector.json como mapa) ni en los secretos (los que tienen valor). Solo nombres.
func (f Ficha) Falta(cfg map[string]any, secretos map[string]bool) []string {
	var r []string
	for _, c := range f.orden {
		if !strings.HasSuffix(f.Configuracion["recolector"][c], "?") && vacio(buscar(cfg, c)) {
			r = append(r, c)
		}
	}
	for _, s := range f.Secretos["recolector"] {
		if !strings.HasSuffix(s, "?") && !secretos[s] {
			r = append(r, s)
		}
	}
	return r
}

// Requeridos para leer: los campos y secretos sin «?», en el orden del archivo.
func (f Ficha) Requeridos() []string { return f.Falta(nil, nil) }

func buscar(cfg map[string]any, ruta string) any {
	var x any = cfg
	for _, p := range strings.Split(ruta, ".") {
		m, ok := x.(map[string]any)
		if !ok {
			return nil
		}
		x = m[p]
	}
	return x
}

func vacio(x any) bool {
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
