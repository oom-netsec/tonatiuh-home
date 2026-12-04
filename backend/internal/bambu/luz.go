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
	ErrNegada = errors.New("la impresora no aceptó el cambio de luz")
	// ErrSinConfirmar: se pidió y la impresora no dijo qué pasó.
	ErrSinConfirmar = errors.New("la impresora no confirmó el cambio de luz")
)

// Luz la prende o apaga y espera a que la impresora lo confirme.
func (c Cuenta) Luz(ctx context.Context, encendida bool) error {
	ctx, fin := context.WithCancel(ctx)
	defer fin()
	x, err := c.abrir(ctx)
	if err != nil {
		return err
	}
	defer x.Cerrar()
	modo, n := "off", strconv.Itoa(rand.IntN(1e9))
	if encendida {
		modo = "on"
	}
	if x.Publicar(c.peticion(), fmt.Appendf(nil, `{"system":{"sequence_id":%q,"command":"ledctrl","led_node":"chamber_light","led_mode":%q,"led_on_time":500,"led_off_time":500,"loop_times":0,"interval_time":0}}`, n, modo)) != nil {
		return ErrSinConfirmar
	}
	res := ErrSinConfirmar
	err = x.Leer(func(tema string, d []byte) {
		if tema != c.reporte() {
			return
		}
		if r, hay := confirma(d, n, modo); hay {
			res = r
			fin() // corta la lectura
		}
	})
	if errors.Is(limpio(err), ErrRechazada) {
		return ErrRechazada
	}
	return res
}

// confirma: la respuesta con nuestro número, o un reporte con la luz como se pidió.
func confirma(d []byte, n, modo string) (error, bool) {
	var m struct {
		System struct {
			N       json.RawMessage `json:"sequence_id"`
			Comando string          `json:"command"`
			Result  string          `json:"result"`
		} `json:"system"`
		Print struct {
			Luces []struct {
				Node string `json:"node"`
				Mode string `json:"mode"`
			} `json:"lights_report"`
		} `json:"print"`
	}
	if json.Unmarshal(d, &m) != nil {
		return nil, false
	}
	if m.System.Comando == "ledctrl" && strings.Trim(string(m.System.N), `"`) == n && m.System.Result != "" {
		if strings.EqualFold(m.System.Result, "success") {
			return nil, true
		}
		return ErrNegada, true
	}
	for _, l := range m.Print.Luces {
		if l.Node == "chamber_light" && l.Mode == modo {
			return nil, true
		}
	}
	return nil, false
}
