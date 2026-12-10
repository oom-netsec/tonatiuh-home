package executor

import (
	"errors"

	"tonatiuh/backend/internal/snmp"
	"tonatiuh/backend/internal/texts"
)

// Lo que dice una acción al terminar, por clave (contrato/textos). El español se arma donde siempre.
var stateKey = map[string]string{"up": "action.state.up", "off": "action.state.off", "on": "action.state.on", noLink: "action.state.no_link"}

var failedKey = map[string]string{
	rejection: "action.failed.rejected",
	"error interno: revisa el estado del puerto":                               "action.failed.internal",
	"el ejecutor se reinició sin anotar el final: revisa el estado del puerto": "action.failed.restart",
	"el switch no dejó el valor pedido":                                        "action.failed.not_applied",
	"el puerto está apagado: usa «prender»":                                    "action.failed.off",
	"estado desconocido: el switch no respondió a la lectura final":            "action.failed.state_unknown",
	"quedó abajo (apagado administrativamente)":                                "action.failed.stayed_down",
	"el PoE quedó apagado":                                                     "action.failed.poe_off",
	"el switch no apagó: no se reinició nada":                                  "action.failed.did_not_turn_off",
	"la prueba no terminó a tiempo":                                            "action.failed.cable_timeout",
	"sin recursos en el switch":                                                "action.failed.cable_resources",
	"error interno del switch":                                                 "action.failed.cable_internal",
	"ya hay una prueba corriendo":                                              "action.failed.cable_running",
	"el puerto está apagado":                                                   "action.failed.cable_off",
	"el switch no pudo hacer la prueba":                                        "action.failed.cable_failed",
	"el switch no dejó resultado":                                              "action.failed.cable_no_result",
	"el switch reportó falla al guardar":                                       "action.failed.save",
	"tiempo agotado esperando al switch":                                       "action.failed.save_timeout",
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
	deviceKey  = "action.failed.device"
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
		return texts.T("action.failed.did_not_come_back", "n", maxUploadS)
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
	free := action == "description" || action == "vlan"
	before, hasA := fromState(r.before)
	after, hasD := fromState(r.after)
	if free {
		hasA, hasD = false, false
	}
	if hasA {
		t["before"] = before
	}
	if hasD {
		t["after"] = after
	}
	if len(r.pairs) > 0 {
		t["after"] = texts.T("action.cable", "pairs", r.pairs)
	}
	if r.detail == "" {
		return t
	}
	switch empty := func(s *string) bool { return s == nil || *s == "" }; {
	case !r.ok:
		t["detail"] = fromFailed(r.detail, r.err)
	case action == "save":
		t["detail"] = texts.T("action.saved")
	case len(r.pairs) > 0:
		t["detail"] = t["after"]
	case action == "bounce" && view(r.after) == noLink:
		t["detail"] = texts.T("action.no_link_as_before")
	case free && equal(r.before, r.after) && empty(r.after):
		t["detail"] = texts.T("action.already_set_empty")
	case free && equal(r.before, r.after):
		t["detail"] = texts.T("action.already_set_value", "value", *r.after)
	case free && empty(r.before) && !empty(r.after):
		t["detail"] = texts.T("action.change_from_empty", "after", *r.after)
	case free && empty(r.after) && !empty(r.before):
		t["detail"] = texts.T("action.change_to_empty", "before", *r.before)
	case free && !empty(r.before):
		t["detail"] = texts.T("action.change_value", "before", *r.before, "after", *r.after)
	case hasD && (action == "bounce" || action == "poe_restart"):
		t["detail"] = texts.T("action.restarted", "value", after)
	case hasD && r.before == nil:
		t["detail"] = after
	case hasA && hasD && equal(r.before, r.after):
		t["detail"] = texts.T("action.already_set", "value", after)
	case hasA && hasD:
		t["detail"] = texts.T("action.change", "before", before, "after", after)
	}
	return t
}
