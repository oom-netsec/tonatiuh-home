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

// principal es la clave del switch de siempre.
const main = reading.Main

// otrosSwitches: las claves que se conocen, por lo leído o porque su fuente ya mandó algo (aunque sea un error); en orden.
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

// claveSwitch: la pedida, o el principal si no se pide; una que no se conoce no existe y nunca cae en el principal.
func (s *Server) switchKey(c *string) (string, error) {
	if c == nil || *c == main {
		return main, nil
	}
	if slices.Contains(s.othersSwitches(), *c) {
		return *c, nil
	}
	return "", fault.NotFound("No hay un switch «%s»", *c).T("error.switch.no_existe", "clave", *c)
}

// escribe: si el ejecutor escribe en ese switch (el principal, siempre).
func (s *Server) writes(keyName string) bool {
	return keyName == main || slices.Contains(s.Actions.Write(), keyName)
}

// escribible: la clave pedida, si se le puede escribir.
func (s *Server) writable(c *string) (string, error) {
	keyName, err := s.switchKey(c)
	if err == nil && !s.writes(keyName) {
		err = fault.Conflict("sin_escritura", "El switch «%s» solo se lee: el ejecutor no lo tiene configurado para escribir", keyName).T("error.switch.sin_escritura", "clave", keyName)
	}
	return keyName, err
}

// soloAcciones: planes y simulacros todavía solo en el principal; en otro switch se niegan y nunca caen en él.
func (s *Server) actionsOnly(c *string) error {
	keyName, err := s.writable(c)
	if err == nil && keyName != main {
		err = fault.Conflict("solo_acciones", "En «%s» por ahora no hay planes de puerto: solo en el principal", keyName).T("error.switch.solo_acciones", "clave", keyName)
	}
	return err
}

// Switches: el principal primero (aunque no se haya leído), y los demás por clave.
func (s *Server) Switches(context.Context, api.SwitchesRequestObject) (api.SwitchesResponseObject, error) {
	r := api.Switches200JSONResponse{}
	for _, c := range append([]string{main}, s.othersSwitches()...) {
		r = append(r, s.switchSummary(c))
	}
	return r, nil
}

// resumenSwitch de una clave: su equipo es el del inventario con su dirección; su nombre, el de ese equipo o la clave.
func (s *Server) switchSummary(c string) api.SwitchSummary {
	d, wasRead := s.LiveHub.Snapshot().FromSwitch(c)
	x := api.SwitchSummary{Key: c, Main: c == main, Source: reading.SwitchSource(c), Writes: s.writes(c), Name: c, Read: notZero(wasRead)}
	var device string
	if d != nil {
		n := len(d.Ports)
		x.Ports = &n
		device = s.deviceWith(d.Host)
	}
	if device == "" && c == main { // sin su dirección (una lectura sin clave): el switch del inventario, como siempre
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

// NombreSwitch con que se dice dónde está algo en un switch que no es el principal.
func (s *Server) SwitchName(keyName string) string { return s.switchSummary(keyName).Name }

// equipoCon esa dirección: el único en uso con esa IP fija en el inventario (un switch la tiene). No pasa por las series ni por lo que se
// ve en la red: nombrar un switch es parte de decir dónde está una MAC.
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
