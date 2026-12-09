// Package ordenes es el vocabulario entre el núcleo y el ejecutor.
package orders

import (
	"cmp"
	"time"

	"tonatiuh/backend/internal/scheduler"
	"tonatiuh/backend/internal/texts"
)

// Acciones es la lista cerrada (contrato/acciones.yaml).
var Actions = []string{"apagar", "prender", "bounce", "descripcion", "vlan", "poe_apagar", "poe_prender", "poe_reiniciar", "probar_cable", "guardar"}

// Nombres con que la interfaz llama a cada una, en español.
var names = map[string]string{"apagar": "Apagar", "prender": "Prender", "bounce": "Reiniciar enlace", "descripcion": "Descripción", "vlan": "VLAN", "poe_apagar": "Cortar PoE", "poe_prender": "Dar PoE", "poe_reiniciar": "Reiniciar PoE", "probar_cable": "Probar cable", "guardar": "Guardar en el switch"}

// Nombre de una acción para una persona.
func Name(action string) string { return cmp.Or(names[action], action) }

// PIN pide verificar el PIN para algo que no es una acción de red.
type PIN struct {
	PIN    string `json:"pin"`
	Origin string `json:"origen"`
}

// Luz de la impresora 3D.
type Light struct {
	On bool `json:"encendida"`
}

// Accion que se pide ejecutar. ID lo pone el núcleo.
type Action struct {
	Switch    string  `json:"switch,omitempty"` // clave, si no es el principal
	ID        string  `json:"id"`
	Action    string  `json:"accion"`
	Port      *string `json:"puerto"`
	Value     *string `json:"valor"`
	PIN       string  `json:"pin"`
	Origin    string  `json:"origen"`
	Confirmed bool    `json:"confirmado"`
}

// Fases de una acción.
const (
	InProgress = "en_curso"
	Done       = "hecha"
	Failed     = "fallo"
)

// Estado de una acción aceptada.
type State struct {
	Switch string      `json:"switch,omitempty"` // clave, si no es el principal
	ID     string      `json:"id"`
	Action string      `json:"accion"`
	Port   *string     `json:"puerto"`
	Phase  string      `json:"fase"`
	Before *string     `json:"antes"`
	After  *string     `json:"despues"`
	Detail string      `json:"detalle"`
	Start  time.Time   `json:"inicio"`
	End    *time.Time  `json:"fin"`
	Texts  texts.Texts `json:"textos,omitempty"` // lo mismo por clave; no se guarda con la acción
	LastsS int         `json:"duraS,omitempty"`  // lo que suele tardar como mucho
	Step   string      `json:"paso,omitempty"`   // en qué va, mientras corre
	Raw    string      `json:"crudo,omitempty"`  // lo que dijo el aparato, con sus direcciones: solo para la bitácora
	Who    string      `json:"quien,omitempty"`  // lo pone el núcleo
	// el cambio programado que la pidió; lo pone el núcleo
	Scheduled string `json:"programada,omitempty"`
}

// Disponible dice qué se puede hacer en un puerto (nulo = el switch entero).
type Available struct {
	Port          *string         `json:"puerto"`
	Actions       []string        `json:"acciones"`
	Warning       *string         `json:"aviso"`
	NotReason     *string         `json:"motivoNo"`
	Limited       []Limited       `json:"limitadas"`
	NotApplicable []NotApplicable `json:"noAplica"`
	// lo que se puede programar, y si nada, por qué
	Schedulable    []string `json:"programables"`
	NotSchedulable *string  `json:"noProgramable"`
}

// Limitada: la vista SNMP del switch no la deja (rechazada), o no se sabe (sin_comprobar).
type Limited struct {
	Action string      `json:"accion"`
	State  string      `json:"estado"`
	Reason string      `json:"motivo"`
	Texts  texts.Texts `json:"textos"`
}

// NoAplica: por qué no se ofrece.
type NotApplicable struct {
	Action string      `json:"accion"`
	Reason string      `json:"motivo"`
	Texts  texts.Texts `json:"textos"`
}

// Protegido es la regla de un puerto.
// SinProtegidos: el motivo de otro switch al que no se escribe porque su lista falta, está vacía o no se entiende.
const NoProtected = "No se escribe en este switch: falta su lista de protegidos, está vacía o no se entiende"

// SinCDP: el de otro switch cuya tabla CDP no se pudo leer: no se sabe cuál puerto es el enlace con otro switch.
const NoCDP = "No se escribe en este switch: no se pudo leer su tabla CDP y no se sabe cuál puerto es el enlace con otro switch"

type Protected struct {
	Blocks    []string `json:"bloquea,omitempty"`
	Warning   string   `json:"aviso,omitempty"`
	VPNBlocks []string `json:"vpnBloquea,omitempty"`
	Link      string   `json:"enlace,omitempty"` // el switch vecino, si es un enlace entre switches (protegido siempre)
}

// Config que se pide copiar del switch.
const (
	Running = "corriendo"
	Start   = "arranque"
)

// CambioPlan es un cambio de un plan de puerto. Si: cómo debe estar ahora; si no está así, no se hace nada.
type PlanChange struct {
	Line   string  `json:"renglon"`
	Action string  `json:"accion"`
	Value  *string `json:"valor"`
	Yes    string  `json:"si"`
}

// Vecino: lo que hay detrás del puerto y cómo reconocerlo (el nombre por CDP o la MAC).
type Neighbor struct {
	Type string `json:"tipo"` // cdp | mac | enlace
	Name string `json:"nombre"`
	MAC  string `json:"mac,omitempty"`
}

// Plan de varios cambios de un puerto, con un solo PIN. Cada uno se lee de vuelta; si algo no queda o lo de detrás no vuelve, se regresa todo.
type Plan struct {
	Switch    string       `json:"switch,omitempty"` // clave, si no es el principal
	ID        string       `json:"id"`
	Port      string       `json:"puerto"`
	Changes   []PlanChange `json:"cambios"`
	Neighbor  *Neighbor    `json:"vecino"`
	NeighborS int          `json:"vecinoS"`
	PIN       string       `json:"pin"`
	Origin    string       `json:"origen"`
	Confirmed bool         `json:"confirmado"`
	Part      string       `json:"parte"`
}

// Partes de un plan. Regresar insiste con lo que no se pudo regresar: sus cambios van como se hicieron (Si: cómo estaba; Valor: cómo lo dejó el plan).
const (
	ApplyPart  = "aplicar"
	OnPart     = "prender"
	UndoPart   = "deshacer"
	RevertPart = "regresar"
)

// PlanAcciones que puede llevar cada parte, en ese orden. Nunca «guardar».
var ActionsPlan = map[string][]string{
	ApplyPart:  {"descripcion", "vlan", "poe_apagar"},
	OnPart:     {"prender"},
	UndoPart:   {"apagar", "poe_prender", "vlan", "descripcion"},
	RevertPart: {"descripcion", "vlan", "poe_apagar", "prender"},
}

// Deshecha: algo no quedó y se regresó todo. Con Fallo, no se pudo regresar; con Revisar, no se sabe cómo quedó.
const (
	Undone = "deshecha"
	Review = "revisar"
)

// Cómo va cada cambio de un plan.
const (
	Pending      = "pendiente"
	Tried        = "intentado" // se mandó y no se sabe si quedó
	Remained     = "quedo"
	NotApplied   = "no_quedo"
	Returned     = "se_deshizo"
	UnknownKnows = "no_se_sabe"
	Different    = "distinto" // ni como estaba ni como el plan lo dejó: alguien lo cambió
)

// HechoPlan es cómo va un cambio.
type PlanDone struct {
	Line   string    `json:"renglon"`
	Action string    `json:"accion"`
	Before string    `json:"antes"`
	Want   string    `json:"quiero"`
	State  string    `json:"estado"`
	Read   *string   `json:"leido,omitempty"` // lo último leído, si es otra cosa
	When   time.Time `json:"cuando"`
}

// EscrituraPlan es cada cosa que se escribió, también al regresar.
type PlanWrite struct {
	Action string    `json:"accion"`
	Before string    `json:"antes"`
	After  string    `json:"despues"`
	OK     bool      `json:"ok"`
	Start  time.Time `json:"inicio"`
	When   time.Time `json:"cuando"`
}

// EstadoPlan de uno aceptado.
type PlanState struct {
	Switch string      `json:"switch,omitempty"` // clave, si no es el principal
	ID     string      `json:"id"`
	Port   string      `json:"puerto"`
	Phase  string      `json:"fase"`
	Step   string      `json:"paso,omitempty"`
	Line   string      `json:"renglon,omitempty"`
	Done   []PlanDone  `json:"hechos"`
	Writes []PlanWrite `json:"escrituras"`
	Detail string      `json:"detalle"`
	Texts  texts.Texts `json:"textos,omitempty"`
	Raw    string      `json:"crudo,omitempty"`
	Start  time.Time   `json:"inicio"`
	End    *time.Time  `json:"fin"`
	LastsS int         `json:"duraS"`
}

// Inversa de una acción de plan, según cómo estaba.
func Reverse(action, before string) string {
	switch action {
	case "apagar", "prender":
		if before == "apagado" {
			return "apagar"
		}
		return "prender"
	case "poe_apagar", "poe_prender":
		if before == "apagado" {
			return "poe_apagar"
		}
		return "poe_prender"
	}
	return action
}

// Objetivo: el valor en que debe quedar.
func Target(action string, value *string) string {
	switch action {
	case "apagar", "poe_apagar":
		return "apagado"
	case "prender", "poe_prender":
		return "prendido"
	}
	if value == nil {
		return ""
	}
	return *value
}

// Permiso de un cambio programado: se da con el PIN y lo guarda el ejecutor. Sin él no se corre nada.
type Permission struct {
	Switch      string         `json:"switch,omitempty"` // clave, si no es el principal
	ID          string         `json:"id"`
	Action      string         `json:"accion"`
	Port        string         `json:"puerto"`
	Value       *string        `json:"valor"`
	When        scheduler.When `json:"cuando"`
	Timezone    string         `json:"zona"`
	Who         string         `json:"quien"`
	Origin      string         `json:"origen"`
	Confirmed   bool           `json:"confirmado"`
	Created     time.Time      `json:"creado"`
	Description string         `json:"descripcion"` // la del puerto al programar: si cambia, ya no es el mismo
	Last        time.Time      `json:"ultima"`      // la última ocasión que se gastó
	InList      bool           `json:"enLista"`     // el puerto estaba en protegidos.json al programar…
	Warning     string         `json:"aviso"`       // …y con este aviso: si cambia, ya no es lo que se aceptó
	Fingerprint string         `json:"huella"`      // del PIN con que se dio; no sale del ejecutor
	Revoked     bool           `json:"revocado"`    // el PIN cambió
}

// PermisoNuevo con el PIN que lo da; el PIN no se guarda.
type NewPermission struct {
	Permission        // su Switch dice a qué switch va
	PIN        string `json:"pin"`
}

// Ocasion de un permiso: a qué hora le tocaba y con qué id corre la acción.
type Occasion struct {
	ID  string    `json:"id"`
	Due time.Time `json:"tocaba"`
}
