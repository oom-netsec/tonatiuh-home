package ejecutor

import (
	"errors"

	"tonatiuh/backend/internal/snmp"
	"tonatiuh/backend/internal/textos"
)

// Lo que dice una acción al terminar, por clave (contrato/textos). El español se arma donde siempre.
var claveEstado = map[string]string{"arriba": "accion.estado.arriba", "apagado": "accion.estado.apagado", "prendido": "accion.estado.prendido", sinEnlace: "accion.estado.sin_enlace"}

var claveFallo = map[string]string{
	rechazo: "accion.fallo.rechazado",
	"error interno: revisa el estado del puerto":                               "accion.fallo.interno",
	"el ejecutor se reinició sin anotar el final: revisa el estado del puerto": "accion.fallo.reinicio",
	"el switch no dejó el valor pedido":                                        "accion.fallo.no_quedo",
	"el puerto está apagado: usa «prender»":                                    "accion.fallo.apagado",
	"estado desconocido: el switch no respondió a la lectura final":            "accion.fallo.desconocido",
	"quedó abajo (apagado administrativamente)":                                "accion.fallo.quedo_abajo",
	"el PoE quedó apagado":                                                     "accion.fallo.poe_apagado",
	"el switch no apagó: no se reinició nada":                                  "accion.fallo.no_apago",
	"la prueba no terminó a tiempo":                                            "accion.fallo.cable_tiempo",
	"sin recursos en el switch":                                                "accion.fallo.cable_recursos",
	"error interno del switch":                                                 "accion.fallo.cable_interno",
	"ya hay una prueba corriendo":                                              "accion.fallo.cable_corriendo",
	"el puerto está apagado":                                                   "accion.fallo.cable_apagado",
	"el switch no pudo hacer la prueba":                                        "accion.fallo.cable_no_pudo",
	"el switch no dejó resultado":                                              "accion.fallo.cable_sin_resultado",
	"el switch reportó falla al guardar":                                       "accion.fallo.guardar",
	"tiempo agotado esperando al switch":                                       "accion.fallo.guardar_tiempo",
}

const noVolvio = "prendido, pero el enlace no volvió en 60 s"

// dicho es un error con su texto por clave.
type dicho struct {
	error
	dice string // sin lo crudo
	t    textos.Texto
}

func (d dicho) Unwrap() error { return d.error }

const (
	noContesta  = "el equipo no contesta"
	rechazo     = "el equipo rechazó el cambio"
	claveEquipo = "accion.fallo.equipo"
)

// publico es lo que se dice de un error a todas las pantallas. El crudo, con sus direcciones, va aparte.
func publico(err error) string {
	var d dicho
	switch {
	case errors.As(err, &d):
		return d.dice
	case errors.Is(err, snmp.ErrRechazado):
		return rechazo
	case claveFallo[err.Error()] != "":
		return err.Error()
	}
	return noContesta
}

func deFallo(detalle string, err error) textos.Texto {
	var d dicho
	switch k := claveFallo[detalle]; {
	case errors.As(err, &d):
		return d.t
	case k != "":
		return textos.T(k)
	case detalle == noVolvio:
		return textos.T("accion.fallo.no_volvio", "n", subidaMaxS)
	}
	return textos.T(claveEquipo)
}

func deEstado(s *string) (textos.Texto, bool) {
	if s == nil || claveEstado[*s] == "" {
		return textos.Texto{}, false
	}
	return textos.T(claveEstado[*s]), true
}

// porClave de un resultado. Una descripción o una VLAN es lo que puso alguien: va tal cual.
func (r resultado) porClave(accion string) textos.Textos {
	t := textos.Textos{}
	libre := accion == "descripcion" || accion == "vlan"
	antes, hayA := deEstado(r.antes)
	despues, hayD := deEstado(r.despues)
	if libre {
		hayA, hayD = false, false
	}
	if hayA {
		t["antes"] = antes
	}
	if hayD {
		t["despues"] = despues
	}
	if len(r.pares) > 0 {
		t["despues"] = textos.T("accion.cable", "pares", r.pares)
	}
	if r.detalle == "" {
		return t
	}
	switch vacio := func(s *string) bool { return s == nil || *s == "" }; {
	case !r.ok:
		t["detalle"] = deFallo(r.detalle, r.err)
	case accion == "guardar":
		t["detalle"] = textos.T("accion.guardada")
	case len(r.pares) > 0:
		t["detalle"] = t["despues"]
	case accion == "bounce" && ver(r.despues) == sinEnlace:
		t["detalle"] = textos.T("accion.sin_enlace_como_antes")
	case libre && igual(r.antes, r.despues) && vacio(r.despues):
		t["detalle"] = textos.T("accion.ya_estaba_vacia")
	case libre && igual(r.antes, r.despues):
		t["detalle"] = textos.T("accion.ya_estaba_valor", "valor", *r.despues)
	case libre && vacio(r.antes) && !vacio(r.despues):
		t["detalle"] = textos.T("accion.cambio_de_vacia", "despues", *r.despues)
	case libre && vacio(r.despues) && !vacio(r.antes):
		t["detalle"] = textos.T("accion.cambio_a_vacia", "antes", *r.antes)
	case libre && !vacio(r.antes):
		t["detalle"] = textos.T("accion.cambio_valor", "antes", *r.antes, "despues", *r.despues)
	case hayD && (accion == "bounce" || accion == "poe_reiniciar"):
		t["detalle"] = textos.T("accion.reiniciado", "valor", despues)
	case hayD && r.antes == nil:
		t["detalle"] = despues
	case hayA && hayD && igual(r.antes, r.despues):
		t["detalle"] = textos.T("accion.ya_estaba", "valor", despues)
	case hayA && hayD:
		t["detalle"] = textos.T("accion.cambio", "antes", antes, "despues", despues)
	}
	return t
}
