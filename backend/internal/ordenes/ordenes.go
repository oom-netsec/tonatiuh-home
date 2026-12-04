// Package ordenes es el vocabulario entre el núcleo y el ejecutor.
package ordenes

import (
	"cmp"
	"time"

	"tonatiuh/backend/internal/agenda"
	"tonatiuh/backend/internal/textos"
)

// Acciones es la lista cerrada (contrato/acciones.yaml).
var Acciones = []string{"apagar", "prender", "bounce", "descripcion", "vlan", "poe_apagar", "poe_prender", "poe_reiniciar", "probar_cable", "guardar"}

// Nombres con que la interfaz llama a cada una, en español.
var nombres = map[string]string{"apagar": "Apagar", "prender": "Prender", "bounce": "Reiniciar enlace", "descripcion": "Descripción", "vlan": "VLAN", "poe_apagar": "Cortar PoE", "poe_prender": "Dar PoE", "poe_reiniciar": "Reiniciar PoE", "probar_cable": "Probar cable", "guardar": "Guardar en el switch"}

// Nombre de una acción para una persona.
func Nombre(accion string) string { return cmp.Or(nombres[accion], accion) }

// PIN pide verificar el PIN para algo que no es una acción de red.
type PIN struct {
	PIN    string `json:"pin"`
	Origen string `json:"origen"`
}

// Luz de la impresora 3D.
type Luz struct {
	Encendida bool `json:"encendida"`
}

// Accion que se pide ejecutar. ID lo pone el núcleo.
type Accion struct {
	Switch     string  `json:"switch,omitempty"` // clave, si no es el principal (1.12)
	ID         string  `json:"id"`
	Accion     string  `json:"accion"`
	Puerto     *string `json:"puerto"`
	Valor      *string `json:"valor"`
	PIN        string  `json:"pin"`
	Origen     string  `json:"origen"`
	Confirmado bool    `json:"confirmado"`
}

// Fases de una acción.
const (
	EnCurso = "en_curso"
	Hecha   = "hecha"
	Fallo   = "fallo"
)

// Estado de una acción aceptada.
type Estado struct {
	Switch  string        `json:"switch,omitempty"` // clave, si no es el principal (1.12)
	ID      string        `json:"id"`
	Accion  string        `json:"accion"`
	Puerto  *string       `json:"puerto"`
	Fase    string        `json:"fase"`
	Antes   *string       `json:"antes"`
	Despues *string       `json:"despues"`
	Detalle string        `json:"detalle"`
	Inicio  time.Time     `json:"inicio"`
	Fin     *time.Time    `json:"fin"`
	Textos  textos.Textos `json:"textos,omitempty"` // lo mismo por clave; no se guarda con la acción
	DuraS   int           `json:"duraS,omitempty"`  // lo que suele tardar como mucho
	Paso    string        `json:"paso,omitempty"`   // en qué va, mientras corre
	Crudo   string        `json:"crudo,omitempty"`  // lo que dijo el aparato, con sus direcciones: solo para la bitácora
	Quien   string        `json:"quien,omitempty"`  // lo pone el núcleo
	// el cambio programado que la pidió; lo pone el núcleo
	Programada string `json:"programada,omitempty"`
}

// Disponible dice qué se puede hacer en un puerto (nulo = el switch entero).
type Disponible struct {
	Puerto    *string    `json:"puerto"`
	Acciones  []string   `json:"acciones"`
	Aviso     *string    `json:"aviso"`
	MotivoNo  *string    `json:"motivoNo"`
	Limitadas []Limitada `json:"limitadas"`
	NoAplica  []NoAplica `json:"noAplica"`
	// lo que se puede programar, y si nada, por qué
	Programables  []string `json:"programables"`
	NoProgramable *string  `json:"noProgramable"`
}

// Limitada: la vista SNMP del switch no la deja (rechazada), o no se sabe (sin_comprobar).
type Limitada struct {
	Accion string        `json:"accion"`
	Estado string        `json:"estado"`
	Motivo string        `json:"motivo"`
	Textos textos.Textos `json:"textos"`
}

// NoAplica: por qué no se ofrece.
type NoAplica struct {
	Accion string        `json:"accion"`
	Motivo string        `json:"motivo"`
	Textos textos.Textos `json:"textos"`
}

// Protegido es la regla de un puerto.
// SinProtegidos: el motivo de otro switch al que no se escribe porque su lista falta, está vacía o no se entiende (1.12).
const SinProtegidos = "No se escribe en este switch: falta su lista de protegidos, está vacía o no se entiende"

// SinCDP: el de otro switch cuya tabla CDP no se pudo leer: no se sabe cuál puerto es el enlace con otro switch (1.12).
const SinCDP = "No se escribe en este switch: no se pudo leer su tabla CDP y no se sabe cuál puerto es el enlace con otro switch"

type Protegido struct {
	Bloquea    []string `json:"bloquea,omitempty"`
	Aviso      string   `json:"aviso,omitempty"`
	VPNBloquea []string `json:"vpnBloquea,omitempty"`
	Enlace     string   `json:"enlace,omitempty"` // el switch vecino, si es un enlace entre switches (protegido siempre, 1.12)
}

// Config que se pide copiar del switch.
const (
	Corriendo = "corriendo"
	Arranque  = "arranque"
)

// CambioPlan es un cambio de un plan de puerto. Si: cómo debe estar ahora; si no está así, no se hace nada.
type CambioPlan struct {
	Renglon string  `json:"renglon"`
	Accion  string  `json:"accion"`
	Valor   *string `json:"valor"`
	Si      string  `json:"si"`
}

// Vecino: lo que hay detrás del puerto y cómo reconocerlo (el nombre por CDP o la MAC).
type Vecino struct {
	Tipo   string `json:"tipo"` // cdp | mac | enlace
	Nombre string `json:"nombre"`
	MAC    string `json:"mac,omitempty"`
}

// Plan de varios cambios de un puerto, con un solo PIN. Cada uno se lee de vuelta; si algo no queda o lo de detrás no vuelve, se regresa todo.
type Plan struct {
	Switch     string       `json:"switch,omitempty"` // clave, si no es el principal (1.12)
	ID         string       `json:"id"`
	Puerto     string       `json:"puerto"`
	Cambios    []CambioPlan `json:"cambios"`
	Vecino     *Vecino      `json:"vecino"`
	VecinoS    int          `json:"vecinoS"`
	PIN        string       `json:"pin"`
	Origen     string       `json:"origen"`
	Confirmado bool         `json:"confirmado"`
	Parte      string       `json:"parte"`
}

// Partes de un plan. Regresar insiste con lo que no se pudo regresar: sus cambios van como se hicieron (Si: cómo estaba; Valor: cómo lo dejó el plan).
const (
	ParteAplicar  = "aplicar"
	PartePrender  = "prender"
	ParteDeshacer = "deshacer"
	ParteRegresar = "regresar"
)

// PlanAcciones que puede llevar cada parte, en ese orden. Nunca «guardar».
var PlanAcciones = map[string][]string{
	ParteAplicar:  {"descripcion", "vlan", "poe_apagar"},
	PartePrender:  {"prender"},
	ParteDeshacer: {"apagar", "poe_prender", "vlan", "descripcion"},
	ParteRegresar: {"descripcion", "vlan", "poe_apagar", "prender"},
}

// Deshecha: algo no quedó y se regresó todo. Con Fallo, no se pudo regresar; con Revisar, no se sabe cómo quedó.
const (
	Deshecha = "deshecha"
	Revisar  = "revisar"
)

// Cómo va cada cambio de un plan.
const (
	Pendiente = "pendiente"
	Intentado = "intentado" // se mandó y no se sabe si quedó
	Quedo     = "quedo"
	NoQuedo   = "no_quedo"
	Regresado = "se_deshizo"
	NoSeSabe  = "no_se_sabe"
	Distinto  = "distinto" // ni como estaba ni como el plan lo dejó: alguien lo cambió
)

// HechoPlan es cómo va un cambio.
type HechoPlan struct {
	Renglon string    `json:"renglon"`
	Accion  string    `json:"accion"`
	Antes   string    `json:"antes"`
	Quiero  string    `json:"quiero"`
	Estado  string    `json:"estado"`
	Leido   *string   `json:"leido,omitempty"` // lo último leído, si es otra cosa
	Cuando  time.Time `json:"cuando"`
}

// EscrituraPlan es cada cosa que se escribió, también al regresar.
type EscrituraPlan struct {
	Accion  string    `json:"accion"`
	Antes   string    `json:"antes"`
	Despues string    `json:"despues"`
	OK      bool      `json:"ok"`
	Inicio  time.Time `json:"inicio"`
	Cuando  time.Time `json:"cuando"`
}

// EstadoPlan de uno aceptado.
type EstadoPlan struct {
	Switch     string          `json:"switch,omitempty"` // clave, si no es el principal (1.12)
	ID         string          `json:"id"`
	Puerto     string          `json:"puerto"`
	Fase       string          `json:"fase"`
	Paso       string          `json:"paso,omitempty"`
	Renglon    string          `json:"renglon,omitempty"`
	Hechos     []HechoPlan     `json:"hechos"`
	Escrituras []EscrituraPlan `json:"escrituras"`
	Detalle    string          `json:"detalle"`
	Textos     textos.Textos   `json:"textos,omitempty"`
	Crudo      string          `json:"crudo,omitempty"`
	Inicio     time.Time       `json:"inicio"`
	Fin        *time.Time      `json:"fin"`
	DuraS      int             `json:"duraS"`
}

// Inversa de una acción de plan, según cómo estaba.
func Inversa(accion, antes string) string {
	switch accion {
	case "apagar", "prender":
		if antes == "apagado" {
			return "apagar"
		}
		return "prender"
	case "poe_apagar", "poe_prender":
		if antes == "apagado" {
			return "poe_apagar"
		}
		return "poe_prender"
	}
	return accion
}

// Objetivo: el valor en que debe quedar.
func Objetivo(accion string, valor *string) string {
	switch accion {
	case "apagar", "poe_apagar":
		return "apagado"
	case "prender", "poe_prender":
		return "prendido"
	}
	if valor == nil {
		return ""
	}
	return *valor
}

// Permiso de un cambio programado: se da con el PIN y lo guarda el ejecutor. Sin él no se corre nada.
type Permiso struct {
	Switch      string        `json:"switch,omitempty"` // clave, si no es el principal (1.12)
	ID          string        `json:"id"`
	Accion      string        `json:"accion"`
	Puerto      string        `json:"puerto"`
	Valor       *string       `json:"valor"`
	Cuando      agenda.Cuando `json:"cuando"`
	Zona        string        `json:"zona"`
	Quien       string        `json:"quien"`
	Origen      string        `json:"origen"`
	Confirmado  bool          `json:"confirmado"`
	Creado      time.Time     `json:"creado"`
	Descripcion string        `json:"descripcion"` // la del puerto al programar: si cambia, ya no es el mismo
	Ultima      time.Time     `json:"ultima"`      // la última ocasión que se gastó
	EnLista     bool          `json:"enLista"`     // el puerto estaba en protegidos.json al programar…
	Aviso       string        `json:"aviso"`       // …y con este aviso: si cambia, ya no es lo que se aceptó
	Huella      string        `json:"huella"`      // del PIN con que se dio; no sale del ejecutor
	Revocado    bool          `json:"revocado"`    // el PIN cambió
}

// PermisoNuevo con el PIN que lo da; el PIN no se guarda.
type PermisoNuevo struct {
	Permiso        // su Switch dice a qué switch va
	PIN     string `json:"pin"`
}

// Ocasion de un permiso: a qué hora le tocaba y con qué id corre la acción.
type Ocasion struct {
	ID     string    `json:"id"`
	Tocaba time.Time `json:"tocaba"`
}
