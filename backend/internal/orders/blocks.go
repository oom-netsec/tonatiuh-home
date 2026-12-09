package orders

import (
	"time"

	"tonatiuh/backend/internal/texts"
)

// Bloquear en el Wi-Fi (contrato/bloqueos.yaml).
const (
	BlockClient = "bloquear"
	Unblock     = "desbloquear"
)

// Estados del controlador.
const (
	NotConfiguredWifi = "no_configurado"
	ReadyWifi         = "listo"
	NotAnswersWifi    = "no_contesta"
	FingerprintWifi   = "huella"
	KeyWifi           = "llave"
	RejectsWifi       = "rechaza"
	UnreadableWifi    = "ilegible"
)

// Cómo quedó, leído de la lista del controlador.
const (
	StayedBlocked      = "bloqueado"
	StayedFree         = "libre"
	StayedUnknownKnows = "no_se_sabe"
)

// De qué es un renglón de la lista.
const (
	HandToWifi     = "a_mano"
	ControllerWifi = "del_controlador"
	NotKnowsWifi   = "no_se_sabe"
)

// Bloqueo que se pide. ID lo pone el núcleo.
type Block struct {
	ID        string `json:"id"`
	Action    string `json:"accion"`
	MAC       string `json:"mac"`
	PIN       string `json:"pin"`
	Origin    string `json:"origen"`
	Confirmed bool   `json:"confirmado"`
}

// Marca con que queda en el controlador: del final del id, que es lo que no se repite.
func Brand(id string) string {
	if len(id) < 8 {
		return ""
	}
	return "Tonatiuh-" + id[len(id)-8:]
}

// CambioWifi es cómo va uno.
type WifiChange struct {
	ID       string      `json:"id"`
	Action   string      `json:"accion"`
	MAC      string      `json:"mac"`
	Phase    string      `json:"fase"`
	Step     string      `json:"paso,omitempty"`
	Remained string      `json:"quedo,omitempty"`
	Session  string      `json:"sesion,omitempty"`
	Detail   string      `json:"detalle"`
	Texts    texts.Texts `json:"textos,omitempty"`
	Start    time.Time   `json:"inicio"`
	End      *time.Time  `json:"fin"`
	LastsS   int         `json:"duraS,omitempty"`
	Raw      string      `json:"crudo,omitempty"` // lo que pasó, con direcciones: solo para la bitácora
}

// Excluido de la lista del controlador.
type Excluded struct {
	MAC   string `json:"mac"`
	Type  string `json:"tipo"`
	Brand string `json:"marca"`
}

// Intocable: nunca se bloquea.
type Untouchable struct {
	MAC  string `json:"mac"`
	Name string `json:"nombre,omitempty"` // opcional: Release no lo escribe
	Why  string `json:"porque"`
}

// Wifi es lo que se sabe del controlador. Nulo = no se sabe.
type Wifi struct {
	State        string         `json:"estado"`
	Missing      []string       `json:"faltan"`
	Read         *time.Time     `json:"leido"`
	Excluded     *[]Excluded    `json:"excluidos"`
	Untouchables *[]Untouchable `json:"intocables"`
	NotReason    string         `json:"motivoNo"` // por qué la lista de intocables no sirve
	Max          int            `json:"maximo"`
	Remain       *int           `json:"quedan"`
	Free         *time.Time     `json:"libre"`
	InProgress   *WifiChange    `json:"enCurso"`
}
