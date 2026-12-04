package servidor

import (
	"context"
	"maps"
	"slices"
	"strings"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/lectura"
)

// principal es la clave del switch de siempre (contrato 1.12).
const principal = lectura.Principal

// otrosSwitches: las claves que se conocen, por lo leído o porque su fuente ya mandó algo (aunque sea un error); en orden.
func (s *Servidor) otrosSwitches() []string {
	r := slices.Collect(maps.Keys(s.Vivo.Foto().Otros))
	for _, f := range s.Vivo.Fuentes() {
		if c, ok := lectura.ClaveSwitch(f.ID); ok && c != principal {
			r = append(r, c)
		}
	}
	slices.Sort(r)
	return slices.Compact(r)
}

// claveSwitch: la pedida, o el principal si no se pide; una que no se conoce no existe y nunca cae en el principal.
func (s *Servidor) claveSwitch(c *string) (string, error) {
	if c == nil || *c == principal {
		return principal, nil
	}
	if slices.Contains(s.otrosSwitches(), *c) {
		return *c, nil
	}
	return "", fallo.NoExiste("No hay un switch «%s»", *c).T("error.switch.no_existe", "clave", *c)
}

// escribe: si el ejecutor escribe en ese switch (el principal, siempre).
func (s *Servidor) escribe(clave string) bool {
	return clave == principal || slices.Contains(s.Acciones.Escriben(), clave)
}

// escribible: la clave pedida, si se le puede escribir.
func (s *Servidor) escribible(c *string) (string, error) {
	clave, err := s.claveSwitch(c)
	if err == nil && !s.escribe(clave) {
		err = fallo.Conflicto("sin_escritura", "El switch «%s» solo se lee: el ejecutor no lo tiene configurado para escribir", clave).T("error.switch.sin_escritura", "clave", clave)
	}
	return clave, err
}

// soloAcciones: planes y simulacros todavía solo en el principal; en otro switch se niegan y nunca caen en él.
func (s *Servidor) soloAcciones(c *string) error {
	clave, err := s.escribible(c)
	if err == nil && clave != principal {
		err = fallo.Conflicto("solo_acciones", "En «%s» por ahora no hay planes de puerto: solo en el principal", clave).T("error.switch.solo_acciones", "clave", clave)
	}
	return err
}

// Switches: el principal primero (aunque no se haya leído), y los demás por clave.
func (s *Servidor) Switches(context.Context, api.SwitchesRequestObject) (api.SwitchesResponseObject, error) {
	r := api.Switches200JSONResponse{}
	for _, c := range append([]string{principal}, s.otrosSwitches()...) {
		r = append(r, s.resumenSwitch(c))
	}
	return r, nil
}

// resumenSwitch de una clave: su equipo es el del inventario con su dirección; su nombre, el de ese equipo o la clave.
func (s *Servidor) resumenSwitch(c string) api.SwitchResumen {
	d, leido := s.Vivo.Foto().DeSwitch(c)
	x := api.SwitchResumen{Clave: c, Principal: c == principal, Fuente: lectura.FuenteSwitch(c), Escribe: s.escribe(c), Nombre: c, Leido: noCero(leido)}
	var equipo string
	if d != nil {
		n := len(d.Puertos)
		x.Puertos = &n
		equipo = s.equipoCon(d.Host)
	}
	if equipo == "" && c == principal { // sin su dirección (una lectura de antes de 1.12): el switch del inventario, como siempre
		if e := s.Inventario.Foto().DeTipo("switch"); e != nil {
			equipo = e.ID
		}
	}
	if e := s.Inventario.Foto().Equipo(equipo); e != nil {
		x.Equipo = uidP(&equipo)
		if strings.TrimSpace(e.Nombre) != "" {
			x.Nombre = e.Nombre
		}
	}
	return x
}

// NombreSwitch con que se dice dónde está algo en un switch que no es el principal.
func (s *Servidor) NombreSwitch(clave string) string { return s.resumenSwitch(clave).Nombre }

// equipoCon esa dirección: el único en uso con esa IP fija en el inventario (un switch la tiene). No pasa por las series ni por lo que se
// ve en la red: nombrar un switch es parte de decir dónde está una MAC.
func (s *Servidor) equipoCon(ip string) string {
	if ip == "" {
		return ""
	}
	var r []string
	for _, e := range s.Inventario.Foto().Vigentes() {
		if e.Etapa == inventario.EnUso && e.IPFija() == ip {
			r = append(r, e.ID)
		}
	}
	if len(r) != 1 {
		return ""
	}
	return r[0]
}
