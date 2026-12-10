// Package orders is the vocabulary between the core and the executor.
package orders

import (
	"cmp"
	"time"

	"tonatiuh/backend/internal/scheduler"
	"tonatiuh/backend/internal/texts"
)

// Actions is the closed list (contract/actions.yaml).
var Actions = []string{"off", "on", "bounce", "description", "vlan", "poe_off", "poe_on", "poe_restart", "cable_test", "save"}

// names the interface gives each one, in English.
var names = map[string]string{"off": "Shut down", "on": "Bring up", "bounce": "Bounce link", "description": "Description", "vlan": "VLAN", "poe_off": "Cut PoE", "poe_on": "Restore PoE", "poe_restart": "Power-cycle PoE", "cable_test": "Test cable", "save": "Save to the switch"}

// Name of an action, for a person.
func Name(action string) string { return cmp.Or(names[action], action) }

// PIN asks to check the PIN for something that is not a network action.
type PIN struct {
	PIN    string `json:"pin"`
	Origin string `json:"origin"`
}

// Light of the 3D printer.
type Light struct {
	On bool `json:"on"`
}

// Action asked to run. The core sets ID.
type Action struct {
	Switch    string  `json:"switch,omitempty"` // key, if not the main one
	ID        string  `json:"id"`
	Action    string  `json:"action"`
	Port      *string `json:"port"`
	Value     *string `json:"value"`
	PIN       string  `json:"pin"`
	Origin    string  `json:"origin"`
	Confirmed bool    `json:"confirmed"`
}

// Phases of an action.
const (
	InProgress = "in_progress"
	Done       = "done"
	Failed     = "failed"
)

// State of an accepted action.
type State struct {
	Switch string      `json:"switch,omitempty"` // key, if not the main one
	ID     string      `json:"id"`
	Action string      `json:"action"`
	Port   *string     `json:"port"`
	Phase  string      `json:"phase"`
	Before *string     `json:"before"`
	After  *string     `json:"after"`
	Detail string      `json:"detail"`
	Start  time.Time   `json:"start"`
	End    *time.Time  `json:"end"`
	Texts  texts.Texts `json:"texts,omitempty"`     // the same, by text key; not stored with the action
	LastsS int         `json:"durationS,omitempty"` // how long it usually takes at most
	Step   string      `json:"step,omitempty"`      // where it is, while it runs
	Raw    string      `json:"raw,omitempty"`       // what the device said, with its addresses: for the audit log only
	Who    string      `json:"who,omitempty"`       // set by the core
	// the scheduled change that asked for it; set by the core
	Scheduled string `json:"scheduledChange,omitempty"`
}

// Available says what can be done on a port (nil = the whole switch).
type Available struct {
	Port          *string         `json:"port"`
	Actions       []string        `json:"actions"`
	Warning       *string         `json:"warning"`
	NotReason     *string         `json:"whyNot"`
	Limited       []Limited       `json:"limited"`
	NotApplicable []NotApplicable `json:"notApplicable"`
	// what can be scheduled, and if nothing, why
	Schedulable    []string `json:"schedulable"`
	NotSchedulable *string  `json:"notSchedulable"`
}

// Limited: the switch's SNMP view does not allow it (rejected), or it is unknown (unchecked).
type Limited struct {
	Action string      `json:"action"`
	State  string      `json:"state"`
	Reason string      `json:"reason"`
	Texts  texts.Texts `json:"texts"`
}

// NotApplicable: why it is not offered.
type NotApplicable struct {
	Action string      `json:"action"`
	Reason string      `json:"reason"`
	Texts  texts.Texts `json:"texts"`
}

// NoProtected is the reason for another switch that is not written to because its list is missing, empty or unreadable.
const NoProtected = "Nothing is written to this switch: its protected-port list is missing, empty or unreadable"

// NoCDP is the reason for another switch whose CDP table could not be read: which port links to another switch is unknown.
const NoCDP = "Nothing is written to this switch: its CDP table could not be read, so the link to another switch is unknown"

// Protected is the rule of a port.
type Protected struct {
	Blocks    []string `json:"blocks,omitempty"`
	Warning   string   `json:"warning,omitempty"`
	VPNBlocks []string `json:"vpnBlocks,omitempty"`
	Link      string   `json:"link,omitempty"` // the neighbor switch, if it is a link between switches (always protected)
}

// Config asked to be copied from the switch.
const (
	Running = "running"
	Start   = "startup"
)

// PlanChange is one change of a port plan. Si: how it must be now; if it is not, nothing is done.
type PlanChange struct {
	Line   string  `json:"line"`
	Action string  `json:"action"`
	Value  *string `json:"value"`
	Si     string  `json:"yes"`
}

// Neighbor: what is behind the port and how to recognize it (its CDP name or its MAC).
type Neighbor struct {
	Type string `json:"type"` // cdp | mac | link
	Name string `json:"name"`
	MAC  string `json:"mac,omitempty"`
}

// Plan of several changes to a port, with a single PIN. Each one is read back; if something does not stay or what is behind does not come back, everything is undone.
type Plan struct {
	Switch    string       `json:"switch,omitempty"` // key, if not the main one
	ID        string       `json:"id"`
	Port      string       `json:"port"`
	Changes   []PlanChange `json:"changes"`
	Neighbor  *Neighbor    `json:"neighbor"`
	NeighborS int          `json:"neighborS"`
	PIN       string       `json:"pin"`
	Origin    string       `json:"origin"`
	Confirmed bool         `json:"confirmed"`
	Part      string       `json:"part"`
}

// Parts of a plan. Revert retries what could not be undone: its changes go as they were made (Si: how it was; Value: how the plan left it).
const (
	ApplyPart  = "apply"
	OnPart     = "on"
	UndoPart   = "undo"
	RevertPart = "revert"
)

// ActionsPlan are the actions each part may carry, in that order. Never «save».
var ActionsPlan = map[string][]string{
	ApplyPart:  {"description", "vlan", "poe_off"},
	OnPart:     {"on"},
	UndoPart:   {"off", "poe_on", "vlan", "description"},
	RevertPart: {"description", "vlan", "poe_off", "on"},
}

// Undone: something did not stay and everything was undone. With Failed, it could not be undone; with Review, how it ended is unknown.
const (
	Undone = "undone"
	Review = "review"
)

// How each change of a plan is going.
const (
	Pending      = "pending"
	Tried        = "tried" // sent, and whether it stayed is unknown
	Remained     = "outcome"
	NotApplied   = "not_applied"
	Returned     = "undone"
	UnknownKnows = "unknown"
	Different    = "different" // neither as it was nor as the plan left it: someone changed it
)

// PlanDone is how one change is going.
type PlanDone struct {
	Line   string    `json:"line"`
	Action string    `json:"action"`
	Before string    `json:"before"`
	Want   string    `json:"want"`
	State  string    `json:"state"`
	Read   *string   `json:"read,omitempty"` // the last value read, if it is something else
	When   time.Time `json:"when"`
}

// PlanWrite is each thing that was written, also when undoing.
type PlanWrite struct {
	Action string    `json:"action"`
	Before string    `json:"before"`
	After  string    `json:"after"`
	OK     bool      `json:"ok"`
	Start  time.Time `json:"start"`
	When   time.Time `json:"when"`
}

// PlanState of an accepted plan.
type PlanState struct {
	Switch string      `json:"switch,omitempty"` // key, if not the main one
	ID     string      `json:"id"`
	Port   string      `json:"port"`
	Phase  string      `json:"phase"`
	Step   string      `json:"step,omitempty"`
	Line   string      `json:"line,omitempty"`
	Done   []PlanDone  `json:"done"`
	Writes []PlanWrite `json:"writes"`
	Detail string      `json:"detail"`
	Texts  texts.Texts `json:"texts,omitempty"`
	Raw    string      `json:"raw,omitempty"`
	Start  time.Time   `json:"start"`
	End    *time.Time  `json:"end"`
	LastsS int         `json:"durationS"`
}

// Reverse of a plan action, given how it was.
func Reverse(action, before string) string {
	switch action {
	case "off", "on":
		if before == "off" {
			return "off"
		}
		return "on"
	case "poe_off", "poe_on":
		if before == "off" {
			return "poe_off"
		}
		return "poe_on"
	}
	return action
}

// Target is the value it must end at.
func Target(action string, value *string) string {
	switch action {
	case "off", "poe_off":
		return "off"
	case "on", "poe_on":
		return "on"
	}
	if value == nil {
		return ""
	}
	return *value
}

// Permission for a scheduled change: given with the PIN and kept by the executor. Without it nothing runs.
type Permission struct {
	Switch      string         `json:"switch,omitempty"` // key, if not the main one
	ID          string         `json:"id"`
	Action      string         `json:"action"`
	Port        string         `json:"port"`
	Value       *string        `json:"value"`
	When        scheduler.When `json:"when"`
	Timezone    string         `json:"timezone"`
	Who         string         `json:"who"`
	Origin      string         `json:"origin"`
	Confirmed   bool           `json:"confirmed"`
	Created     time.Time      `json:"created"`
	Description string         `json:"description"` // the port's, when scheduled: if it changes, it is no longer the same
	Last        time.Time      `json:"last"`        // the last occasion used up
	InList      bool           `json:"listed"`      // the port was in protected.json when scheduled…
	Warning     string         `json:"warning"`     // …with this warning: if it changes, it is no longer what was accepted
	Fingerprint string         `json:"fingerprint"` // of the PIN it was given with; never leaves the executor
	Revoked     bool           `json:"revoked"`     // the PIN changed
}

// NewPermission with the PIN that grants it; the PIN is not stored.
type NewPermission struct {
	Permission        // its Switch says which switch it goes to
	PIN        string `json:"pin"`
}

// Occasion of a permission: when it was due and the id the action runs with.
type Occasion struct {
	ID  string    `json:"id"`
	Due time.Time `json:"due"`
}
