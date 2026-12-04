// Package plantillas dice qué haría una plantilla en un puerto y cómo quedó. No toca nada: recibe lo leído y contesta.
package plantillas

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"

	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/textos"
)

//go:embed plantillas.yaml
var cruda []byte // copia de contrato/plantillas.yaml; generar.sh la pone y CI la compara

// Renglon de una plantilla.
type Renglon struct {
	ID           string `yaml:"id"`
	Renglon      string `yaml:"renglon"`
	Familia      string `yaml:"familia"`
	Via          string `yaml:"via"`
	Quitar       string `yaml:"quitar"`
	Callado      string `yaml:"callado"`
	Corta        bool   `yaml:"corta"`
	PorComprobar bool   `yaml:"porComprobar"`
}

// Plantilla de la lista cerrada.
type Plantilla struct {
	Variables []string  `yaml:"variables"`
	Renglones []Renglon `yaml:"renglones"`
}

type catalogo struct {
	Prohibidos []string `yaml:"prohibidos"`
	Variables  struct {
		Descripcion struct {
			Maximo int    `yaml:"maximo"`
			Patron string `yaml:"patron"`
		} `yaml:"descripcion"`
		VLAN struct {
			Defecto int `yaml:"defecto"`
		} `yaml:"vlan"`
	} `yaml:"variables"`
	Esperas struct {
		Enlace int `yaml:"enlace"`
		Vecino int `yaml:"vecino"`
		ConPoE int `yaml:"conPoe"`
	} `yaml:"esperas"`
	Plantillas map[string]Plantilla `yaml:"plantillas"`
}

// Todo el catálogo.
var Todo = func() (c catalogo) {
	if err := yaml.Unmarshal(cruda, &c); err != nil {
		panic(err) // va dentro del programa: la prueba lo ve antes
	}
	return c
}()

// IDs en orden.
var IDs = []string{"ap", "pc"}

var formaDescripcion = regexp.MustCompile(Todo.Variables.Descripcion.Patron)

// DescripcionValida según el catálogo.
func DescripcionValida(d string) bool {
	return len(d) <= Todo.Variables.Descripcion.Maximo && formaDescripcion.MatchString(d)
}

// Valores de las variables.
type Valores struct {
	Descripcion string
	VLAN        int
}

// Hoy es cómo está lo que Tonatiuh puede cambiar, leído del switch.
type Hoy struct {
	VLANs       []int // las que existen
	Descripcion string
	VLAN        *int
	Apagado     bool
	PoE         bool // da energía
	PoEApagado  bool
}

// Config de un puerto: sus renglones y los generales.
type Config struct{ Bloque, Generales []string }

// Estados de un renglón en el simulacro.
const (
	YaEsta   = "ya_esta"
	Cambia   = "cambia"
	NoSeSabe = "no_se_sabe"
)

// Paso es un renglón ya resuelto.
type Paso struct {
	ID      string  `json:"id"`
	AMano   bool    `json:"aMano"`
	Comando string  `json:"comando"`
	Antes   *string `json:"antes"`
	Estado  string  `json:"estado"`
	Motivo  string  `json:"motivo,omitempty"` // clave; vacía si no hay qué decir
	Corta   bool    `json:"corta"`
	Duda    bool    `json:"duda"` // su texto es de memoria
	Quitar  string  `json:"quitar"`
	// lo que hace Tonatiuh
	Accion string  `json:"accion,omitempty"`
	Valor  *string `json:"valor,omitempty"`
	Si     string  `json:"si,omitempty"`
}

// Motivos que puede dar un paso.
const (
	Heredado = "planpuerto.motivo.heredado"
	SinPoE   = "accion.no_aplica.sin_poe"
)

var dichos = map[string]string{Heredado: "Puede venir de una regla general o de una plantilla del propio switch", SinPoE: "Este puerto no da energía"}

// Dicho de un motivo, en español y por clave.
func Dicho(clave string) (string, textos.Texto) {
	switch clave {
	case Heredado:
		return dichos[clave], textos.T("planpuerto.motivo.heredado")
	case SinPoE:
		return dichos[clave], textos.T("accion.no_aplica.sin_poe")
	}
	return "", textos.Texto{}
}

// Nombre de un renglón, en español y por clave.
func Nombre(id string) (string, textos.Texto) {
	switch id {
	case "descripcion":
		return "Descripción", textos.T("plantilla.renglon.descripcion")
	case "modo":
		return "Modo de acceso", textos.T("plantilla.renglon.modo")
	case "vlan":
		return "VLAN", textos.T("plantilla.renglon.vlan")
	case "negociar":
		return "No negociar troncal", textos.T("plantilla.renglon.negociar")
	case "poe":
		return "Energía (PoE)", textos.T("plantilla.renglon.poe")
	case "tormenta":
		return "Freno a tormentas de difusión", textos.T("plantilla.renglon.tormenta")
	case "portfast":
		return "Red al conectarse (portfast)", textos.T("plantilla.renglon.portfast")
	case "bpduguard":
		return "Protección contra lazos (bpduguard)", textos.T("plantilla.renglon.bpduguard")
	case "prender":
		return "Prender el puerto", textos.T("plantilla.renglon.prender")
	}
	return id, textos.Texto{}
}

// NombrePlantilla en español y por clave.
func NombrePlantilla(id string) (string, textos.Texto) {
	if id == "ap" {
		return "Para AP", textos.T("plantilla.ap.nombre")
	}
	return "Para PC", textos.T("plantilla.pc.nombre")
}

// modoPoE: de la familia «power inline», solo estos son el modo; consumption, police o port son otra cosa y pueden estar a la vez.
var modoPoE = regexp.MustCompile(`^power inline (?:(?:auto|static)(?: max \d+)?|never)$`)

var formaPuerto = regexp.MustCompile(`^Gi(\d+/\d+)$`)

// Bloque de un puerto («Gi0/5») en la configuración del switch. Falso si no está.
func Bloque(renglones []string, puerto string) ([]string, bool) {
	m := formaPuerto.FindStringSubmatch(puerto)
	if m == nil {
		return nil, false
	}
	r, dentro := []string{}, false
	for _, l := range renglones {
		switch {
		case l == "interface GigabitEthernet"+m[1]:
			dentro = true
		case dentro && strings.HasPrefix(l, " "):
			r = append(r, l)
		case dentro:
			return r, true
		}
	}
	return r, dentro
}

// conocidos: lo único que puede tener un puerto para ponerle una plantilla.
var conocidos = regexp.MustCompile(`^(?:` + strings.Join([]string{
	`description .+`, `(?:no )?shutdown`, `switchport access vlan \d+`, `switchport mode access`, `switchport nonegotiate`,
	`power inline (?:(?:auto|static)(?: max \d+)?|never|consumption \d+|police(?: action (?:log|errdisable))?|port priority (?:high|low))`,
	`storm-control (?:broadcast|multicast|unicast) level (?:(?:bps|pps) )?\d+(?:\.\d+)?[kmg]?(?: \d+(?:\.\d+)?[kmg]?)?`, `storm-control action (?:shutdown|trap)`,
	`spanning-tree portfast(?: edge| disable)?`, `spanning-tree bpduguard (?:enable|disable)`, `spanning-tree link-type (?:point-to-point|shared)`,
	`(?:no )?cdp enable`, `(?:no )?lldp (?:transmit|receive)`, `load-interval \d+`}, "|") + `)$`)

// Desconocido: el primer renglón del puerto que no está en la lista; vacío si todos.
func Desconocido(bloque []string) string {
	for _, l := range bloque {
		if t := strings.TrimSpace(l); t != "" && t != "!" && !conocidos.MatchString(t) {
			return l
		}
	}
	return ""
}

// deFamilia: el renglón que hoy ocupa ese lugar; el exacto si está.
func deFamilia(bloque []string, familia, exacto string) *string {
	var r *string
	for _, l := range bloque {
		l = strings.TrimSpace(l)
		if l == exacto {
			return &l
		}
		if r == nil && (l == familia || strings.HasPrefix(l, familia+" ")) && (familia != "power inline" || modoPoE.MatchString(l)) {
			r = &l
		}
	}
	return r
}

// heredado: no está escrito en el puerto, pero puede valer por otra parte.
func heredado(c Config, id string) bool {
	for _, l := range c.Generales {
		bpdu := strings.Contains(l, "bpduguard")
		if strings.HasPrefix(l, "spanning-tree portfast ") && strings.HasSuffix(l, " default") && (id == "portfast" && !bpdu && !strings.Contains(l, "bpdufilter") || id == "bpduguard" && bpdu) {
			return true
		}
	}
	return false
}

// Simular una plantilla. Lo que Tonatiuh cambia se compara con lo leído del switch; lo demás, con la configuración.
func Simular(id string, v Valores, c Config, h Hoy) []Paso {
	var r []Paso
	for _, x := range Todo.Plantillas[id].Renglones {
		comando := strings.NewReplacer("{descripcion}", v.Descripcion, "{vlan}", strconv.Itoa(v.VLAN)).Replace(x.Renglon)
		p := Paso{ID: x.ID, Comando: comando, Estado: Cambia, Corta: x.Corta, Duda: x.PorComprobar, Quitar: x.Quitar, AMano: x.Via == "copiar"}
		if !p.AMano {
			p.Accion = x.Via
			deTonatiuh(&p, v, c, h, x)
		} else {
			p.Antes = deFamilia(c.Bloque, x.Familia, comando)
			switch {
			case p.Antes != nil && *p.Antes == comando:
				p.Estado = YaEsta
			case p.Antes == nil && heredado(c, x.ID):
				p.Estado, p.Motivo = NoSeSabe, Heredado
			}
		}
		r = append(r, p)
	}
	return r
}

func deTonatiuh(p *Paso, v Valores, c Config, h Hoy, x Renglon) {
	si := func(b bool) {
		if b {
			p.Estado = YaEsta
		}
	}
	poner := func(t string) { p.Antes = &t }
	// aMano: por SNMP no se podría dejar como estaba; se pega, con el inverso que dice la configuración
	aMano := func(quitar string) {
		p.AMano, p.Accion, p.Valor, p.Si, p.Quitar = true, "", nil, "", quitar
	}
	escrito := deFamilia(c.Bloque, x.Familia, p.Comando)
	switch x.Via {
	case "descripcion":
		p.Valor, p.Si = &v.Descripcion, h.Descripcion
		if h.Descripcion != "" {
			poner("description " + h.Descripcion)
		}
		si(h.Descripcion == v.Descripcion)
		// SNMP la corta en 64 y solo escribe ASCII: una que no cabe no se puede reponer
		if p.Estado == Cambia && h.Descripcion != "" && (!DescripcionValida(h.Descripcion) || len(h.Descripcion) >= Todo.Variables.Descripcion.Maximo && (escrito == nil || *escrito != "description "+h.Descripcion)) {
			aMano("no description")
			if escrito != nil {
				p.Antes = escrito
			}
		}
	case "vlan":
		n := strconv.Itoa(v.VLAN)
		p.Valor = &n
		if h.VLAN != nil {
			p.Si = strconv.Itoa(*h.VLAN)
			poner("switchport access vlan " + p.Si)
			si(*h.VLAN == v.VLAN)
			if p.Estado == Cambia && !slices.Contains(h.VLANs, *h.VLAN) { // la de antes ya no existe: el switch no la dejaría poner
				aMano("no switchport access vlan")
			}
		} else {
			p.Antes = deFamilia(c.Bloque, x.Familia, p.Comando)
			p.Si = "1"
			if p.Antes != nil {
				p.Si = strings.TrimSpace(strings.TrimPrefix(*p.Antes, x.Familia))
			}
			si(p.Si == n)
		}
	case "poe_apagar":
		p.Si = "prendido"
		switch {
		case !h.PoE:
			p.Estado, p.Motivo = YaEsta, SinPoE
		case h.PoEApagado:
			poner(p.Comando)
			p.Estado = YaEsta
		default:
			if escrito != nil && *escrito != p.Comando {
				p.Antes = escrito
				if *escrito != "power inline auto" { // prenderlo por SNMP no repone «static» ni su tope
					aMano("no power inline")
				}
			}
		}
	case "prender":
		p.Si = "apagado"
		if h.Apagado {
			poner("shutdown")
		}
		si(!h.Apagado)
	}
}

func interfaz(puerto string) string {
	return "interface " + strings.Replace(puerto, "Gi", "GigabitEthernet", 1)
}

func envolver(puerto string, l []string) []string {
	if len(l) == 0 {
		return []string{}
	}
	return append(append([]string{"configure terminal", interfaz(puerto)}, l...), "end")
}

// Copiar lo que falta pegar, y lo que lo regresa a como estaba.
func Copiar(puerto string, ps []Paso) (copiar, inverso []string) {
	for _, p := range ps {
		if !p.AMano || p.Estado == YaEsta {
			continue
		}
		copiar = append(copiar, p.Comando)
		vuelta := p.Quitar
		if p.Antes != nil {
			vuelta = *p.Antes
		}
		inverso = append(inverso, vuelta)
	}
	return envolver(puerto, copiar), envolver(puerto, inverso)
}

// Huella de lo que se aprobó, con lo que hay detrás y lo que se espera.
func Huella(puerto, plantilla string, ps []Paso, v *ordenes.Vecino, corta bool, esperaS int) string {
	j, err := json.Marshal([]any{puerto, plantilla, ps, v, corta, esperaS})
	if err != nil {
		panic(err) // solo textos y booleanos
	}
	s := sha256.Sum256(j)
	return hex.EncodeToString(s[:])
}

// Comprobar un renglón en la configuración leída: cómo quedó y, si es otra cosa, qué se leyó.
func Comprobar(plantilla string, p Paso, c Config) (resultado string, leido *string) {
	var x Renglon
	for _, y := range Todo.Plantillas[plantilla].Renglones {
		if y.ID == p.ID {
			x = y
		}
	}
	l := deFamilia(c.Bloque, x.Familia, p.Comando)
	switch {
	case l != nil && *l == p.Comando, l == nil && x.Callado != "" && x.Callado == p.Comando, p.Motivo == SinPoE:
		return ordenes.Quedo, nil
	case l == nil && p.ID == "descripcion" && p.Comando == "description ":
		return ordenes.Quedo, nil
	case x.Via == "prender":
		return ordenes.Pendiente, l
	case l == nil && heredado(c, p.ID):
		return NoSeSabe, nil
	case l == nil:
		return "falta", nil
	}
	return "distinto", l
}
