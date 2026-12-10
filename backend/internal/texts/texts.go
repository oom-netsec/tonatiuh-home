// Package texts carries, next to the English each package builds, the key and data with which the interface says it in another language
// (contract/texts). Nothing is translated here.
package texts

import "maps"

// Text is a text by key. The data go unformatted and with the type the catalog says.
type Text struct {
	Key  string         `json:"key"`
	Data map[string]any `json:"data"`
}

// Texts maps a field to its text.
type Texts map[string]Text

// Port is a port with its description, if it has one.
type Port struct {
	Port        string  `json:"port"`
	Description *string `json:"description"`
}

// Pair is a pair of a cable test.
type Pair struct {
	Pins     string  `json:"pins"`
	State    string  `json:"state"`
	Distance *int    `json:"distance"`
	Unit     *string `json:"unit"`
	// IsDistance: «length» if it is the pair's length (good, unterminated); «failure» if it is the distance to the fault (open, short…).
	// Nil without a distance.
	IsDistance *string `json:"isDistance"`
}

// Watchman is set by tests: it checks every text built against the catalog. In service it is nil.
var Watchman func(Text)

// T builds a text: a key and name, value pairs.
func T(keyName string, data ...any) Text {
	t := Text{keyName, map[string]any{}}
	for i := 0; i+1 < len(data); i += 2 {
		t.Data[data[i].(string)] = data[i+1]
	}
	if Watchman != nil {
		Watchman(t)
	}
	return t
}

// Con adds one; it never changes the one it receives.
func (t Texts) Con(field string, x Text) Texts {
	r := maps.Clone(t)
	if r == nil {
		r = Texts{}
	}
	r[field] = x
	return r
}
