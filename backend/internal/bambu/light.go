package bambu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
)

var (
	// ErrNegada: la impresora contestó que no.
	ErrDenied = errors.New("la impresora no aceptó el cambio de luz")
	// ErrSinConfirmar: se pidió y la impresora no dijo qué pasó.
	ErrNoConfirm = errors.New("la impresora no confirmó el cambio de luz")
)

// Luz la prende o apaga y espera a que la impresora lo confirme.
func (c Account) Light(ctx context.Context, on bool) error {
	ctx, end := context.WithCancel(ctx)
	defer end()
	x, err := c.open(ctx)
	if err != nil {
		return err
	}
	defer x.Close()
	mode, n := "off", strconv.Itoa(rand.IntN(1e9))
	if on {
		mode = "on"
	}
	if x.Publish(c.request(), fmt.Appendf(nil, `{"system":{"sequence_id":%q,"command":"ledctrl","led_node":"chamber_light","led_mode":%q,"led_on_time":500,"led_off_time":500,"loop_times":0,"interval_time":0}}`, n, mode)) != nil {
		return ErrNoConfirm
	}
	res := ErrNoConfirm
	err = x.Read(func(topic string, d []byte) {
		if topic != c.report() {
			return
		}
		if r, there := confirms(d, n, mode); there {
			res = r
			end() // corta la lectura
		}
	})
	if errors.Is(clean(err), ErrRejected) {
		return ErrRejected
	}
	return res
}

// confirma: la respuesta con nuestro número, o un reporte con la luz como se pidió.
func confirms(d []byte, n, mode string) (error, bool) {
	var m struct {
		System struct {
			N       json.RawMessage `json:"sequence_id"`
			Command string          `json:"command"`
			Result  string          `json:"result"`
		} `json:"system"`
		Print struct {
			Lights []struct {
				Node string `json:"node"`
				Mode string `json:"mode"`
			} `json:"lights_report"`
		} `json:"print"`
	}
	if json.Unmarshal(d, &m) != nil {
		return nil, false
	}
	if m.System.Command == "ledctrl" && strings.Trim(string(m.System.N), `"`) == n && m.System.Result != "" {
		if strings.EqualFold(m.System.Result, "success") {
			return nil, true
		}
		return ErrDenied, true
	}
	for _, l := range m.Print.Lights {
		if l.Node == "chamber_light" && l.Mode == mode {
			return nil, true
		}
	}
	return nil, false
}
