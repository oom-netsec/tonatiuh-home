package informes

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/textos"
)

// PuertoEstudio: por ahí entra el Wi-Fi del TP-Link del estudio, en planta baja, si no se sabe otro (Base.PuertoTplink, 1.17).
const (
	PuertoEstudio = "Gi0/3"
	pisoEstudio   = "pb"
	gracia        = 10 * 60 // s: los iPhone duermen el Wi-Fi con la pantalla apagada
)

// Presente dice si un equipo seguido está en casa.
type Presente struct {
	Equipo *inventario.Equipo
	EnCasa bool
	Piso   *string
	Donde  string
	Textos textos.Textos
	Vista  *int64
}

// Presencia ahora. El Wi-Fi Cisco gana: dice el piso con más precisión.
func (b Base) Presencia(clientes []lectura.Cliente, puertos []lectura.Puerto) []Presente {
	cable := map[string]string{}
	for _, p := range puertos {
		if p.Vecino == nil {
			for _, m := range p.MACs {
				cable[m.MAC] = p.Puerto
			}
		}
	}
	vistos := b.S.Vistos()
	r := []Presente{}
	for _, e := range b.Inv.Presencia() {
		x, t := Presente{Equipo: e, Donde: "fuera"}, textos.T("lugar.fuera")
		macs := e.MACs()
		for _, m := range macs {
			if v, hay := vistos[m]; hay && (x.Vista == nil || v.Ultima > *x.Vista) {
				u := v.Ultima
				x.Vista = &u
			}
		}
		ahora := b.ahora()
		if i := slices.IndexFunc(clientes, func(c lectura.Cliente) bool { return slices.Contains(macs, c.MAC) }); i >= 0 {
			x.EnCasa, x.Piso, x.Donde, x.Vista = true, b.Inv.PisoDeAP(clientes[i].AP), "AP "+clientes[i].AP, &ahora
			t = textos.T("lugar.ap", "ap", clientes[i].AP)
		} else if i := slices.IndexFunc(macs, func(m string) bool { return cable[m] != "" }); i >= 0 {
			x.EnCasa, x.Vista, x.Donde = true, &ahora, "switch "+cable[macs[i]]
			t = textos.T("lugar.switch", "puerto", cable[macs[i]])
			if cable[macs[i]] == cmp.Or(b.PuertoTplink, PuertoEstudio) {
				p := pisoEstudio
				x.Piso, x.Donde = &p, "estudio (Wi-Fi del TP-Link)"
				t = textos.T("lugar.estudio")
			}
		} else if x.Vista != nil && ahora-*x.Vista <= gracia {
			x.EnCasa, x.Donde = true, fmt.Sprintf("visto hace %d min", (ahora-*x.Vista)/60)
			t = textos.T("lugar.visto_hace", "hace", (ahora-*x.Vista)/60*60)
		}
		x.Textos = textos.Textos{"donde": t}
		r = append(r, x)
	}
	return r
}

// Franja de la línea de tiempo.
type Franja struct {
	Desde, Hasta int64
	EnCasa       bool
	Piso         *string
}

type intervalo struct {
	ini, fin int64
	piso     *string
	ritmo    int64 // la gracia entre este y el siguiente: la de siempre, o el ritmo del TP-Link (1.20)
}

// LineaPresencia: franjas en casa / fuera y de piso. El switch recuerda una MAC 5 min: donde el Wi-Fi Cisco la ve, gana.
func (b Base) LineaPresencia(ctx context.Context, e *inventario.Equipo, horas int) ([]Franja, error) {
	ini, fin := b.ahora()-int64(horas)*3600, b.ahora()+1
	var wifi, cable []intervalo
	var porEWC, porTplink bool
	for _, m := range e.MACs() {
		w, err := b.S.DeCliente(ctx, m, ini, fin)
		if err != nil {
			return nil, err
		}
		for _, t := range w {
			piso := b.Inv.PisoDeAP(t.AP)
			if t.AP == lectura.APTplink { // 1.20: el TP-Link está en el estudio
				p := pisoEstudio
				piso = &p
				porTplink = true
			} else {
				porEWC = true
			}
			ritmo := int64(gracia)
			if t.AP == lectura.APTplink {
				ritmo = series.HuecoTplink
			}
			wifi = append(wifi, intervalo{max(t.Desde, ini), t.Hasta, piso, ritmo})
		}
		c, err := b.S.Cable(ctx, m, ini, fin)
		if err != nil {
			return nil, err
		}
		for _, t := range c {
			p := pisoEstudio
			cable = append(cable, intervalo{max(t.Desde, ini), t.Hasta, &p, gracia})
		}
	}
	// hueco donde no midió lo que lo ve: por Wi-Fi, el EWC y sus AP; por cable, el switch (revisión de 1.16). Si usa los dos, basta
	// con que uno no haya medido: ahí no se sabe dónde estaba.
	var huecos [][2]int64
	for _, x := range []struct {
		usa    bool
		patron string
	}{{porEWC, "ap.*"}, {porTplink, "tplink.*"}, {len(cable) > 0, "sw.*"}} { // lo que se guarda en cada lectura del EWC (sus AP), del TP-Link (1.20) y del switch
		if !x.usa {
			continue
		}
		h, err := b.S.Huecos(ctx, ini, fin, gracia, x.patron)
		if err != nil {
			return nil, err
		}
		huecos = append(huecos, h...)
	}
	return sinHuecos(franjas(slices.Concat(wifi, restar(cable, wifi))), juntarHuecos(huecos)), nil
}

// juntarHuecos en orden y sin encimarse.
func juntarHuecos(l [][2]int64) [][2]int64 {
	slices.SortFunc(l, func(a, b [2]int64) int { return int(a[0] - b[0]) })
	var r [][2]int64
	for _, h := range l {
		if n := len(r); n > 0 && h[0] <= r[n-1][1] {
			r[n-1][1] = max(r[n-1][1], h[1])
			continue
		}
		r = append(r, h)
	}
	return r
}

// sinHuecos (1.16): lo que no se midió no es «fuera»; esas partes de una franja de fuera no salen.
func sinHuecos(l []Franja, huecos [][2]int64) []Franja {
	r := []Franja{}
	for _, f := range l {
		if f.EnCasa {
			r = append(r, f)
			continue
		}
		for _, h := range huecos {
			if h[1] <= f.Desde || h[0] >= f.Hasta {
				continue
			}
			if h[0] > f.Desde {
				r = append(r, Franja{f.Desde, h[0], false, nil})
			}
			f.Desde = h[1]
		}
		if f.Desde < f.Hasta {
			r = append(r, f)
		}
	}
	return r
}

// restar quita de cable lo que el Wi-Fi cubre, con un minuto de margen.
func restar(cable, wifi []intervalo) []intervalo {
	for _, w := range wifi {
		a, z := w.ini-series.CadaLectura-30, w.fin+series.CadaLectura+30
		var r []intervalo
		for _, c := range cable {
			if z < c.ini || a > c.fin {
				r = append(r, c)
				continue
			}
			if c.ini < a {
				r = append(r, intervalo{c.ini, a, c.piso, c.ritmo})
			}
			if c.fin > z {
				r = append(r, intervalo{z, c.fin, c.piso, c.ritmo})
			}
		}
		cable = r
	}
	return cable
}

func franjas(l []intervalo) []Franja {
	slices.SortStableFunc(l, func(a, b intervalo) int { return int(a.ini - b.ini) })
	r := []Franja{}
	var ritmo int64 // el del último intervalo
	for _, x := range l {
		n := len(r)
		if n == 0 {
			r, ritmo = append(r, Franja{x.ini, x.fin, true, x.piso}), x.ritmo
			continue
		}
		u := &r[n-1]
		mismoPiso := texto(u.Piso) == texto(x.piso)
		g := max(gracia, ritmo, x.ritmo)
		ritmo = x.ritmo
		switch {
		case x.ini-u.Hasta > g:
			r = append(r, Franja{u.Hasta, x.ini, false, nil}, Franja{x.ini, x.fin, true, x.piso})
		case mismoPiso:
			u.Hasta = max(u.Hasta, x.fin)
		default:
			u.Hasta = max(u.Hasta, x.ini)
			r = append(r, Franja{u.Hasta, max(u.Hasta, x.fin), true, x.piso})
		}
	}
	return r
}

// SinIdentificar: clientes Wi-Fi sin nombre en el inventario.
func (b Base) SinIdentificar(clientes []lectura.Cliente) []lectura.Cliente {
	r := []lectura.Cliente{}
	for _, c := range clientes {
		if b.Inv.Nombre(c.MAC) == "" {
			r = append(r, c)
		}
	}
	return r
}
