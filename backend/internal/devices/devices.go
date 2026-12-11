// Package devices is the catalog of supported devices (contract/devices.yaml): per brand and family, which connector reads it (or
// discovery only), what is seen and what is not, how far it was verified and the steps to enable it. «Add device» searches it.
package devices

import (
	_ "embed"
	"fmt"
	"path"
	"strings"

	"go.yaml.in/yaml/v4"
)

//go:embed devices.yaml
var raw []byte // copy of contract/devices.yaml; generate.sh puts it here and CI compares it

// Levels of verification, from most to least.
var Levels = []string{"hardware", "vendor_software", "recorded", "community"}

// Verified says how far a device was tested, on what and with which Tonatiuh version.
type Verified struct {
	Level    string `yaml:"level"`
	TestedOn string `yaml:"testedOn"`
	Tonatiuh string `yaml:"tonatiuh"`
}

// Device is a catalog entry. Sees, Misses and Steps are English; their texts are device.<id>.<part>.<i>.
type Device struct {
	ID        string    `yaml:"-"`
	Brand     string    `yaml:"brand"`
	Family    string    `yaml:"family"`
	Models    []string  `yaml:"models"` // glob patterns, case-insensitive
	Connector string    `yaml:"connector"`
	Verified  *Verified `yaml:"verified"` // nil: not verified yet
	Guide     string    `yaml:"guide"`
	Sees      []string  `yaml:"sees"`
	Misses    []string  `yaml:"misses"`
	Steps     []string  `yaml:"steps"`
}

// Matches reports whether a model name fits one of the patterns. It is the catalog's reference rule: the server does not search (the
// web app does), and contract/device-models.yaml holds the cases both are checked against.
func (d Device) Matches(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	for _, p := range d.Models {
		if ok, _ := path.Match(strings.ToLower(p), m); ok {
			return true
		}
	}
	return false
}

var list, upcoming = load()

func load() ([]Device, []string) {
	var d struct {
		Upcoming []string  `yaml:"upcoming"`
		Devices  yaml.Node `yaml:"devices"`
	}
	if err := yaml.Unmarshal(raw, &d); err != nil {
		panic(err)
	}
	n := d.Devices.Content
	r := make([]Device, 0, len(n)/2)
	for i := 0; i+1 < len(n); i += 2 { // file order: the catalog reads as written
		x := Device{}
		if err := n[i+1].Decode(&x); err != nil {
			panic(fmt.Sprintf("devices.yaml, %s: %v", n[i].Value, err))
		}
		x.ID = n[i].Value
		r = append(r, x)
	}
	return r, d.Upcoming
}

// List of devices, in file order.
func List() []Device { return list }

// Upcoming connectors: in the catalog, not compiled in yet.
func Upcoming() []string { return upcoming }

// From the catalog, by id.
func From(id string) (Device, bool) {
	for _, d := range list {
		if d.ID == id {
			return d, true
		}
	}
	return Device{}, false
}
