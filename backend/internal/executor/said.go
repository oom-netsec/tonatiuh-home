package executor

import (
	"errors"

	"tonatiuh/backend/internal/snmp"
	"tonatiuh/backend/internal/texts"
)

// What an action says when it ends, by key (contract/texts). The plain text is built where it always was.
var stateKey = map[string]string{"up": "action.state.up", "off": "action.state.off", "on": "action.state.on", noLink: "action.state.no_link"}

var failedKey = map[string]string{
	rejection: "action.failed.rejected",
	"internal error: check the port's status":                                       "action.failed.internal",
	"the executor restarted without recording the outcome: check the port's status": "action.failed.restart",
	"the switch didn't keep the requested value":                                    "action.failed.not_applied",
	"the port is shut down: use “Bring up”":                                         "action.failed.off",
	"unknown status: the switch didn't answer the final read":                       "action.failed.state_unknown",
	"it stayed down (administratively down)":                                        "action.failed.stayed_down",
	"PoE stayed off":                                                                "action.failed.poe_off",
	"the switch didn't shut it down: nothing was restarted":                         "action.failed.did_not_turn_off",
	"the test didn't finish in time":                                                "action.failed.cable_timeout",
	"the switch is out of resources":                                                "action.failed.cable_resources",
	"internal switch error":                                                         "action.failed.cable_internal",
	"a test is already running":                                                     "action.failed.cable_running",
	"the port is shut down":                                                         "action.failed.cable_off",
	"the switch couldn't run the test":                                              "action.failed.cable_failed",
	"the switch returned no result":                                                 "action.failed.cable_no_result",
	"the switch reported an error while saving":                                     "action.failed.save",
	"timed out waiting for the switch":                                              "action.failed.save_timeout",
}

const notReturned = "on, but the link didn't come back in 60 s"

// said is an error with its text by key.
type said struct {
	error
	says string // without the raw part
	t    texts.Text
}

func (d said) Unwrap() error { return d.error }

const (
	notAnswers = "the device is not responding"
	rejection  = "the device rejected the change"
	deviceKey  = "action.failed.device"
)

// public is what every screen is told about an error. The raw one, with its addresses, goes separately.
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

// byKey of a result. A description or a VLAN is what someone typed: it goes as is.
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
