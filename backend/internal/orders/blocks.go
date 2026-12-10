package orders

import (
	"time"

	"tonatiuh/backend/internal/texts"
)

// Blocking on the Wi-Fi (contract/blocks.yaml).
const (
	BlockClient = "block"
	Unblock     = "unblock"
)

// States of the controller.
const (
	NotConfiguredWifi = "not_configured"
	ReadyWifi         = "ready"
	NotAnswersWifi    = "not_answering"
	FingerprintWifi   = "fingerprint"
	KeyWifi           = "key"
	RejectsWifi       = "reject"
	UnreadableWifi    = "unreadable"
)

// How it ended, read from the controller's list.
const (
	StayedBlocked      = "blocked"
	StayedFree         = "free"
	StayedUnknownKnows = "unknown"
)

// What a row of the list comes from.
const (
	HandToWifi     = "manual"
	ControllerWifi = "from_controller"
	NotKnowsWifi   = "unknown"
)

// Block asked for. The core sets ID.
type Block struct {
	ID        string `json:"id"`
	Action    string `json:"action"`
	MAC       string `json:"mac"`
	PIN       string `json:"pin"`
	Origin    string `json:"origin"`
	Confirmed bool   `json:"confirmed"`
}

// Brand it is tagged with on the controller: from the end of the id, the part that does not repeat.
func Brand(id string) string {
	if len(id) < 8 {
		return ""
	}
	return "Tonatiuh-" + id[len(id)-8:]
}

// WifiChange is how one is going.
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
	Raw      string      `json:"raw,omitempty"` // what happened, with addresses: for the audit log only
}

// Excluded from the controller's list.
type Excluded struct {
	MAC   string `json:"mac"`
	Type  string `json:"type"`
	Brand string `json:"brand"`
}

// Untouchable: never blocked.
type Untouchable struct {
	MAC  string `json:"mac"`
	Name string `json:"name,omitempty"` // optional: Release does not write it
	Why  string `json:"why"`
}

// Wifi is what is known about the controller. Nil = unknown.
type Wifi struct {
	State        string         `json:"state"`
	Missing      []string       `json:"missing"`
	Read         *time.Time     `json:"read"`
	Excluded     *[]Excluded    `json:"excluded"`
	Untouchables *[]Untouchable `json:"untouchables"`
	NotReason    string         `json:"whyNot"` // why the untouchables list is not usable
	Max          int            `json:"max"`
	Remain       *int           `json:"remain"`
	Free         *time.Time     `json:"free"`
	InProgress   *WifiChange    `json:"inProgress"`
}
