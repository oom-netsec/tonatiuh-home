package server

import (
	"context"
	"maps"
	"slices"
	"strings"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/reading"
)

// main is the key of the usual switch.
const main = reading.Main

// othersSwitches: the known keys, from what was read or because their source already sent something (even an error); sorted.
func (s *Server) othersSwitches() []string {
	r := slices.Collect(maps.Keys(s.LiveHub.Snapshot().Others))
	for _, f := range s.LiveHub.Sources() {
		if c, ok := reading.SwitchKey(f.ID); ok && c != main {
			r = append(r, c)
		}
	}
	slices.Sort(r)
	return slices.Compact(r)
}

// switchKey: the one asked for, or the main one if none; an unknown key doesn't exist and never falls back to the main one.
func (s *Server) switchKey(c *string) (string, error) {
	if c == nil || *c == main {
		return main, nil
	}
	if slices.Contains(s.othersSwitches(), *c) {
		return *c, nil
	}
	return "", fault.NotFound("There is no switch “%s”", *c).T("error.switch.not_found", "key", *c)
}

// writes: whether the executor writes to that switch (always the main one).
func (s *Server) writes(keyName string) bool {
	return keyName == main || slices.Contains(s.Actions.Write(), keyName)
}

// writable: the key asked for, if it can be written to.
func (s *Server) writable(c *string) (string, error) {
	keyName, err := s.switchKey(c)
	if err == nil && !s.writes(keyName) {
		err = fault.Conflict("no_write_access", "Switch “%s” is read-only: the executor is not set up to write to it", keyName).T("error.switch.no_write_access", "key", keyName)
	}
	return keyName, err
}

// actionsOnly: plans and dry runs are still only on the main switch; on another switch they are refused and never fall back to it.
func (s *Server) actionsOnly(c *string) error {
	keyName, err := s.writable(c)
	if err == nil && keyName != main {
		err = fault.Conflict("actions_only", "On “%s” there are no port plans for now: only on the main switch", keyName).T("error.switch.actions_only", "key", keyName)
	}
	return err
}

// Switches: the main one first (even if not read yet), then the others by key.
func (s *Server) Switches(context.Context, api.SwitchesRequestObject) (api.SwitchesResponseObject, error) {
	r := api.Switches200JSONResponse{}
	for _, c := range append([]string{main}, s.othersSwitches()...) {
		r = append(r, s.switchSummary(c))
	}
	return r, nil
}

// switchSummary of a key: its device is the inventory one with its address; its name, that device's or the key.
func (s *Server) switchSummary(c string) api.SwitchSummary {
	d, wasRead := s.LiveHub.Snapshot().FromSwitch(c)
	x := api.SwitchSummary{Key: c, Main: c == main, Source: reading.SwitchSource(c), Writes: s.writes(c), Name: c, Read: notZero(wasRead)}
	var device string
	if d != nil {
		n := len(d.Ports)
		x.Ports = &n
		device = s.deviceWith(d.Host)
	}
	if device == "" && c == main { // without its address (a reading without a key): the inventory's switch, as always
		if e := s.Inventory.Snapshot().FromType("switch"); e != nil {
			device = e.ID
		}
	}
	if e := s.Inventory.Snapshot().Device(device); e != nil {
		x.Device = uidP(&device)
		if strings.TrimSpace(e.Name) != "" {
			x.Name = e.Name
		}
	}
	return x
}

// SwitchName used to say where something is on a switch other than the main one.
func (s *Server) SwitchName(keyName string) string { return s.switchSummary(keyName).Name }

// deviceWith that address: the only in-use device with that fixed IP in the inventory (a switch has one). It doesn't go through the
// series or what is seen on the network: naming a switch is part of saying where a MAC is.
func (s *Server) deviceWith(ip string) string {
	if ip == "" {
		return ""
	}
	var r []string
	for _, e := range s.Inventory.Snapshot().Current() {
		if e.Stage == inventory.InUse && e.FixedIP() == ip {
			r = append(r, e.ID)
		}
	}
	if len(r) != 1 {
		return ""
	}
	return r[0]
}
