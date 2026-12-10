package orders

import (
	"time"

	"tonatiuh/backend/internal/texts"
)

// Bloquear en el Wi-Fi (contrato/bloqueos.yaml).
const (
	BlockClient = "block"
	Unblock     = "unblock"
)

// Estados del controlador.
const (
	NotConfiguredWifi = "not_configured"
	ReadyWifi         = "ready"
	NotAnswersWifi    = "not_answering"
	FingerprintWifi   = "fingerprint"
	KeyWifi           = "key"
	RejectsWifi       = "reject"
	UnreadableWifi    = "unreadable"
)

// Cómo quedó, leído de la lista del controlador.
const (
	StayedBlocked      = "blocked"
	StayedFree         = "free"
	StayedUnknownKnows = "unknown"
)

// De qué es un renglón de la lista.
const (
	HandToWifi     = "manual"
	ControllerWifi = "from_controller"
	NotKnowsWifi   = "unknown"
)

// Bloqueo que se pide. ID lo pone el núcleo.
type Block struct {
	ID        string `json:"id"`
	Action    string `json:"action"`
	MAC       string `json:"mac"`
	PIN       string `json:"pin"`
	Origin    string `json:"origin"`
	Confirmed bool   `json:"confirmed"`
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
	Action   string      `json:"action"`
	MAC      string      `json:"mac"`
	Phase    string      `json:"phase"`
	Step     string      `json:"step,omitempty"`
	Remained string      `json:"outcome,omitempty"`
	Session  string      `json:"session,omitempty"`
	Detail   string      `json:"detail"`
	Texts    texts.Texts `json:"texts,omitempty"`
	Start    time.Time   `json:"start"`
	End      *time.Time  `json:"end"`
	LastsS   int         `json:"durationS,omitempty"`
	Raw      string      `json:"raw,omitempty"` // lo que pasó, con direcciones: solo para la bitácora
}

// Excluido de la lista del controlador.
type Excluded struct {
	MAC   string `json:"mac"`
	Type  string `json:"type"`
	Brand string `json:"brand"`
}

// Intocable: nunca se bloquea.
type Untouchable struct {
	MAC  string `json:"mac"`
	Name string `json:"name,omitempty"` // opcional: Release no lo escribe
	Why  string `json:"why"`
}

// Wifi es lo que se sabe del controlador. Nulo = no se sabe.
type Wifi struct {
	State        string         `json:"state"`
	Missing      []string       `json:"missing"`
	Read         *time.Time     `json:"read"`
	Excluded     *[]Excluded    `json:"excluded"`
	Untouchables *[]Untouchable `json:"untouchables"`
	NotReason    string         `json:"whyNot"` // por qué la lista de intocables no sirve
	Max          int            `json:"max"`
	Remain       *int           `json:"remain"`
	Free         *time.Time     `json:"free"`
	InProgress   *WifiChange    `json:"inProgress"`
}
