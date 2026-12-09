package executor

import (
	"errors"

	"tonatiuh/backend/internal/snmp"
	"tonatiuh/backend/internal/texts"
)

// Lo que dice una acción al terminar, por clave (contrato/textos). El español se arma donde siempre.
var stateKey = map[string]string{"arriba": "accion.estado.arriba", "apagado": "accion.estado.apagado", "prendido": "accion.estado.prendido", noLink: "accion.estado.sin_enlace"}

var failedKey = map[string]string{
	rejection: "accion.fallo.rechazado",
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

const notReturned = "prendido, pero el enlace no volvió en 60 s"

// dicho es un error con su texto por clave.
type said struct {
	error
	says string // sin lo crudo
	t    texts.Text
}

func (d said) Unwrap() error { return d.error }

const (
	notAnswers = "el equipo no contesta"
	rejection  = "el equipo rechazó el cambio"
	deviceKey  = "accion.fallo.equipo"
)

// publico es lo que se dice de un error a todas las pantallas. El crudo, con sus direcciones, va aparte.
func public(err error) string {
	var d said
	switch {
	case errors.As(err, &d):
		return d.says
	case errors.Is(err, snmp.ErrRejected):
		return rejection
	case failedKey[err.Error()] != "":
		return err.Error()
	}
	return notAnswers
}

func fromFailed(detail string, err error) texts.Text {
	var d said
	switch k := failedKey[detail]; {
	case errors.As(err, &d):
		return d.t
	case k != "":
		return texts.T(k)
	case detail == notReturned:
		return texts.T("accion.fallo.no_volvio", "n", maxUploadS)
	}
	return texts.T(deviceKey)
}

func fromState(s *string) (texts.Text, bool) {
	if s == nil || stateKey[*s] == "" {
		return texts.Text{}, false
	}
	return texts.T(stateKey[*s]), true
}

// porClave de un resultado. Una descripción o una VLAN es lo que puso alguien: va tal cual.
func (r result) byKey(action string) texts.Texts {
	t := texts.Texts{}
	free := action == "descripcion" || action == "vlan"
	before, hasA := fromState(r.before)
	after, hasD := fromState(r.after)
	if free {
		hasA, hasD = false, false
	}
	if hasA {
		t["antes"] = before
	}
	if hasD {
		t["despues"] = after
	}
	if len(r.pairs) > 0 {
		t["despues"] = texts.T("accion.cable", "pares", r.pairs)
	}
	if r.detail == "" {
		return t
	}
	switch empty := func(s *string) bool { return s == nil || *s == "" }; {
	case !r.ok:
		t["detalle"] = fromFailed(r.detail, r.err)
	case action == "guardar":
		t["detalle"] = texts.T("accion.guardada")
	case len(r.pairs) > 0:
		t["detalle"] = t["despues"]
	case action == "bounce" && view(r.after) == noLink:
		t["detalle"] = texts.T("accion.sin_enlace_como_antes")
	case free && equal(r.before, r.after) && empty(r.after):
		t["detalle"] = texts.T("accion.ya_estaba_vacia")
	case free && equal(r.before, r.after):
		t["detalle"] = texts.T("accion.ya_estaba_valor", "valor", *r.after)
	case free && empty(r.before) && !empty(r.after):
		t["detalle"] = texts.T("accion.cambio_de_vacia", "despues", *r.after)
	case free && empty(r.after) && !empty(r.before):
		t["detalle"] = texts.T("accion.cambio_a_vacia", "antes", *r.before)
	case free && !empty(r.before):
		t["detalle"] = texts.T("accion.cambio_valor", "antes", *r.before, "despues", *r.after)
	case hasD && (action == "bounce" || action == "poe_reiniciar"):
		t["detalle"] = texts.T("accion.reiniciado", "valor", after)
	case hasD && r.before == nil:
		t["detalle"] = after
	case hasA && hasD && equal(r.before, r.after):
		t["detalle"] = texts.T("accion.ya_estaba", "valor", after)
	case hasA && hasD:
		t["detalle"] = texts.T("accion.cambio", "antes", before, "despues", after)
	}
	return t
}
