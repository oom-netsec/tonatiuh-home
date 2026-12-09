// Package plantillas dice qué haría una plantilla en un puerto y cómo quedó. No toca nada: recibe lo leído y contesta.
package templates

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

	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/texts"
)

//go:embed plantillas.yaml
var raw []byte // copia de contrato/plantillas.yaml; generar.sh la pone y CI la compara

// Renglon de una plantilla.
type Line struct {
	ID         string `yaml:"id"`
	Line       string `yaml:"renglon"`
	Family     string `yaml:"familia"`
	Via        string `yaml:"via"`
	Remove     string `yaml:"quitar"`
	Silent     string `yaml:"callado"`
	Cuts       bool   `yaml:"corta"`
	Unverified bool   `yaml:"porComprobar"`
}

// Plantilla de la lista cerrada.
type Template struct {
	Variables []string `yaml:"variables"`
	Lines     []Line   `yaml:"renglones"`
}

type catalog struct {
	Forbidden []string `yaml:"prohibidos"`
	Variables struct {
		Description struct {
			Max     int    `yaml:"maximo"`
			Pattern string `yaml:"patron"`
		} `yaml:"descripcion"`
		VLAN struct {
			Default int `yaml:"defecto"`
		} `yaml:"vlan"`
	} `yaml:"variables"`
	Waits struct {
		Link     int `yaml:"enlace"`
		Neighbor int `yaml:"vecino"`
		WithPoE  int `yaml:"conPoe"`
	} `yaml:"esperas"`
	Templates map[string]Template `yaml:"plantillas"`
}

// Todo el catálogo.
var All = func() (c catalog) {
	if err := yaml.Unmarshal(raw, &c); err != nil {
		panic(err) // va dentro del programa: la prueba lo ve antes
	}
	return c
}()

// IDs en orden.
var IDs = []string{"ap", "pc"}

var descriptionShape = regexp.MustCompile(All.Variables.Description.Pattern)

// DescripcionValida según el catálogo.
func ValidDescription(d string) bool {
	return len(d) <= All.Variables.Description.Max && descriptionShape.MatchString(d)
}

// Valores de las variables.
type Values struct {
	Description string
	VLAN        int
}

// Hoy es cómo está lo que Tonatiuh puede cambiar, leído del switch.
type Today struct {
	VLANs       []int // las que existen
	Description string
	VLAN        *int
	Off         bool
	PoE         bool // da energía
	PoEOff      bool
}

// Config de un puerto: sus renglones y los generales.
type Config struct{ Block, General []string }

// Estados de un renglón en el simulacro.
const (
	AlreadyIs    = "ya_esta"
	Changes      = "cambia"
	UnknownKnows = "no_se_sabe"
)

// Paso es un renglón ya resuelto.
type Step struct {
	ID      string  `json:"id"`
	Manual  bool    `json:"aMano"`
	Command string  `json:"comando"`
	Before  *string `json:"antes"`
	State   string  `json:"estado"`
	Reason  string  `json:"motivo,omitempty"` // clave; vacía si no hay qué decir
	Cuts    bool    `json:"corta"`
	Doubt   bool    `json:"duda"` // su texto es de memoria
	Remove  string  `json:"quitar"`
	// lo que hace Tonatiuh
	Action string  `json:"accion,omitempty"`
	Value  *string `json:"valor,omitempty"`
	Yes    string  `json:"si,omitempty"`
}

// Motivos que puede dar un paso.
const (
	Legacy = "planpuerto.motivo.heredado"
	NoPoE  = "accion.no_aplica.sin_poe"
)

var said = map[string]string{Legacy: "Puede venir de una regla general o de una plantilla del propio switch", NoPoE: "Este puerto no da energía"}

// Dicho de un motivo, en español y por clave.
func Said(keyName string) (string, texts.Text) {
	switch keyName {
	case Legacy:
		return said[keyName], texts.T("planpuerto.motivo.heredado")
	case NoPoE:
		return said[keyName], texts.T("accion.no_aplica.sin_poe")
	}
	return "", texts.Text{}
}

// Nombre de un renglón, en español y por clave.
func Name(id string) (string, texts.Text) {
	switch id {
	case "descripcion":
		return "Descripción", texts.T("plantilla.renglon.descripcion")
	case "modo":
		return "Modo de acceso", texts.T("plantilla.renglon.modo")
	case "vlan":
		return "VLAN", texts.T("plantilla.renglon.vlan")
	case "negociar":
		return "No negociar troncal", texts.T("plantilla.renglon.negociar")
	case "poe":
		return "Energía (PoE)", texts.T("plantilla.renglon.poe")
	case "tormenta":
		return "Freno a tormentas de difusión", texts.T("plantilla.renglon.tormenta")
	case "portfast":
		return "Red al conectarse (portfast)", texts.T("plantilla.renglon.portfast")
	case "bpduguard":
		return "Protección contra lazos (bpduguard)", texts.T("plantilla.renglon.bpduguard")
	case "prender":
		return "Prender el puerto", texts.T("plantilla.renglon.prender")
	}
	return id, texts.Text{}
}

// NombrePlantilla en español y por clave.
func TemplateName(id string) (string, texts.Text) {
	if id == "ap" {
		return "Para AP", texts.T("plantilla.ap.nombre")
	}
	return "Para PC", texts.T("plantilla.pc.nombre")
}

// modoPoE: de la familia «power inline», solo estos son el modo; consumption, police o port son otra cosa y pueden estar a la vez.
var poeMode = regexp.MustCompile(`^power inline (?:(?:auto|static)(?: max \d+)?|never)$`)

var portShape = regexp.MustCompile(`^Gi(\d+/\d+)$`)

// Bloque de un puerto («Gi0/5») en la configuración del switch. Falso si no está.
func Block(lines []string, port string) ([]string, bool) {
	m := portShape.FindStringSubmatch(port)
	if m == nil {
		return nil, false
	}
	r, inside := []string{}, false
	for _, l := range lines {
		switch {
		case l == "interface GigabitEthernet"+m[1]:
			inside = true
		case inside && strings.HasPrefix(l, " "):
			r = append(r, l)
		case inside:
			return r, true
		}
	}
	return r, inside
}

// conocidos: lo único que puede tener un puerto para ponerle una plantilla.
var known = regexp.MustCompile(`^(?:` + strings.Join([]string{
	`description .+`, `(?:no )?shutdown`, `switchport access vlan \d+`, `switchport mode access`, `switchport nonegotiate`,
	`power inline (?:(?:auto|static)(?: max \d+)?|never|consumption \d+|police(?: action (?:log|errdisable))?|port priority (?:high|low))`,
	`storm-control (?:broadcast|multicast|unicast) level (?:(?:bps|pps) )?\d+(?:\.\d+)?[kmg]?(?: \d+(?:\.\d+)?[kmg]?)?`, `storm-control action (?:shutdown|trap)`,
	`spanning-tree portfast(?: edge| disable)?`, `spanning-tree bpduguard (?:enable|disable)`, `spanning-tree link-type (?:point-to-point|shared)`,
	`(?:no )?cdp enable`, `(?:no )?lldp (?:transmit|receive)`, `load-interval \d+`}, "|") + `)$`)

// Desconocido: el primer renglón del puerto que no está en la lista; vacío si todos.
func Unknown(blk []string) string {
	for _, l := range blk {
		if t := strings.TrimSpace(l); t != "" && t != "!" && !known.MatchString(t) {
			return l
		}
	}
	return ""
}

// deFamilia: el renglón que hoy ocupa ese lugar; el exacto si está.
func fromFamily(blk []string, family, exact string) *string {
	var r *string
	for _, l := range blk {
		l = strings.TrimSpace(l)
		if l == exact {
			return &l
		}
		if r == nil && (l == family || strings.HasPrefix(l, family+" ")) && (family != "power inline" || poeMode.MatchString(l)) {
			r = &l
		}
	}
	return r
}

// heredado: no está escrito en el puerto, pero puede valer por otra parte.
func legacy(c Config, id string) bool {
	for _, l := range c.General {
		bpdu := strings.Contains(l, "bpduguard")
		if strings.HasPrefix(l, "spanning-tree portfast ") && strings.HasSuffix(l, " default") && (id == "portfast" && !bpdu && !strings.Contains(l, "bpdufilter") || id == "bpduguard" && bpdu) {
			return true
		}
	}
	return false
}

// Simular una plantilla. Lo que Tonatiuh cambia se compara con lo leído del switch; lo demás, con la configuración.
func Simulate(id string, v Values, c Config, h Today) []Step {
	var r []Step
	for _, x := range All.Templates[id].Lines {
		command := strings.NewReplacer("{descripcion}", v.Description, "{vlan}", strconv.Itoa(v.VLAN)).Replace(x.Line)
		p := Step{ID: x.ID, Command: command, State: Changes, Cuts: x.Cuts, Doubt: x.Unverified, Remove: x.Remove, Manual: x.Via == "copiar"}
		if !p.Manual {
			p.Action = x.Via
			fromTonatiuh(&p, v, c, h, x)
		} else {
			p.Before = fromFamily(c.Block, x.Family, command)
			switch {
			case p.Before != nil && *p.Before == command:
				p.State = AlreadyIs
			case p.Before == nil && legacy(c, x.ID):
				p.State, p.Reason = UnknownKnows, Legacy
			}
		}
		r = append(r, p)
	}
	return r
}

func fromTonatiuh(p *Step, v Values, c Config, h Today, x Line) {
	yes := func(b bool) {
		if b {
			p.State = AlreadyIs
		}
	}
	set := func(t string) { p.Before = &t }
	// aMano: por SNMP no se podría dejar como estaba; se pega, con el inverso que dice la configuración
	manual := func(remove string) {
		p.Manual, p.Action, p.Value, p.Yes, p.Remove = true, "", nil, "", remove
	}
	written := fromFamily(c.Block, x.Family, p.Command)
	switch x.Via {
	case "descripcion":
		p.Value, p.Yes = &v.Description, h.Description
		if h.Description != "" {
			set("description " + h.Description)
		}
		yes(h.Description == v.Description)
		// SNMP la corta en 64 y solo escribe ASCII: una que no cabe no se puede reponer
		if p.State == Changes && h.Description != "" && (!ValidDescription(h.Description) || len(h.Description) >= All.Variables.Description.Max && (written == nil || *written != "description "+h.Description)) {
			manual("no description")
			if written != nil {
				p.Before = written
			}
		}
	case "vlan":
		n := strconv.Itoa(v.VLAN)
		p.Value = &n
		if h.VLAN != nil {
			p.Yes = strconv.Itoa(*h.VLAN)
			set("switchport access vlan " + p.Yes)
			yes(*h.VLAN == v.VLAN)
			if p.State == Changes && !slices.Contains(h.VLANs, *h.VLAN) { // la de antes ya no existe: el switch no la dejaría poner
				manual("no switchport access vlan")
			}
		} else {
			p.Before = fromFamily(c.Block, x.Family, p.Command)
			p.Yes = "1"
			if p.Before != nil {
				p.Yes = strings.TrimSpace(strings.TrimPrefix(*p.Before, x.Family))
			}
			yes(p.Yes == n)
		}
	case "poe_apagar":
		p.Yes = "prendido"
		switch {
		case !h.PoE:
			p.State, p.Reason = AlreadyIs, NoPoE
		case h.PoEOff:
			set(p.Command)
			p.State = AlreadyIs
		default:
			if written != nil && *written != p.Command {
				p.Before = written
				if *written != "power inline auto" { // prenderlo por SNMP no repone «static» ni su tope
					manual("no power inline")
				}
			}
		}
	case "prender":
		p.Yes = "apagado"
		if h.Off {
			set("shutdown")
		}
		yes(!h.Off)
	}
}

func iface(port string) string {
	return "interface " + strings.Replace(port, "Gi", "GigabitEthernet", 1)
}

func wrap(port string, l []string) []string {
	if len(l) == 0 {
		return []string{}
	}
	return append(append([]string{"configure terminal", iface(port)}, l...), "end")
}

// Copiar lo que falta pegar, y lo que lo regresa a como estaba.
func Copy(port string, ps []Step) (copy, reverse []string) {
	for _, p := range ps {
		if !p.Manual || p.State == AlreadyIs {
			continue
		}
		copy = append(copy, p.Command)
		round := p.Remove
		if p.Before != nil {
			round = *p.Before
		}
		reverse = append(reverse, round)
	}
	return wrap(port, copy), wrap(port, reverse)
}

// Huella de lo que se aprobó, con lo que hay detrás y lo que se espera.
func Fingerprint(port, template string, ps []Step, v *orders.Neighbor, cuts bool, waitS int) string {
	j, err := json.Marshal([]any{port, template, ps, v, cuts, waitS})
	if err != nil {
		panic(err) // solo textos y booleanos
	}
	s := sha256.Sum256(j)
	return hex.EncodeToString(s[:])
}

// Comprobar un renglón en la configuración leída: cómo quedó y, si es otra cosa, qué se leyó.
func Check(template string, p Step, c Config) (result string, wasRead *string) {
	var x Line
	for _, and := range All.Templates[template].Lines {
		if and.ID == p.ID {
			x = and
		}
	}
	l := fromFamily(c.Block, x.Family, p.Command)
	switch {
	case l != nil && *l == p.Command, l == nil && x.Silent != "" && x.Silent == p.Command, p.Reason == NoPoE:
		return orders.Remained, nil
	case l == nil && p.ID == "descripcion" && p.Command == "description ":
		return orders.Remained, nil
	case x.Via == "prender":
		return orders.Pending, l
	case l == nil && legacy(c, p.ID):
		return UnknownKnows, nil
	case l == nil:
		return "falta", nil
	}
	return "distinto", l
}
