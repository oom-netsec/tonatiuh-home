package informes

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/syslogred"
	"tonatiuh/backend/internal/textos"
)

const (
	caidasMin    = 2    // en 7 días: una sola puede ser alguien que desconectó el cable
	descartesMin = 1000 // en 24 h
	usoCanalMax  = 50   // % promedio en 24 h
	senalMala    = -75  // dBm promedio en 24 h
	minConectado = 30 * 60
	saltosFijo   = 3 // en 24 h: un equipo que no se mueve
	saltosOtro   = 15
	reconexiones = 10
)

// PatronDominio es lo que se busca en el syslog para explicar una radio apagada.
const PatronDominio = "regulatory domain"

var dominio = regexp.MustCompile(`AP: (\S+) : country code \((\w+)\) and regulatory domain \((\S+)\) mismatch`)

// Hallazgo de salud.
type Hallazgo struct {
	Nivel, Regla, Objeto string
	Equipo, Puerto       *string
	Que, Revisar         string
	Textos               textos.Textos
}

var formaPuerto = regexp.MustCompile(`^Gi\d+/\d+$`)

var orden = map[string]int{"problema": 0, "revisar": 1, "info": 2}

// Motivo de una radio apagada.
type Motivo struct {
	Dicho string
	Texto textos.Texto
}

// MotivosApagado: radio apagada por dominio regulatorio, por MAC de radio sin separadores.
func MotivosApagado(mensajes []syslogred.Mensaje) map[string]Motivo {
	r := map[string]Motivo{}
	for _, m := range mensajes {
		if x := dominio.FindStringSubmatch(m.Texto); x != nil {
			r[strings.ReplaceAll(x[1], ".", "")] = Motivo{fmt.Sprintf("país %s y dominio regulatorio (%s) del AP no coinciden", x[2], x[3]), textos.T("radio.dominio", "pais", x[2], "dominio", x[3])}
		}
	}
	return r
}

// Salud: reglas simples sobre lo que ya se guarda. Los problemas primero.
func (b Base) Salud(ctx context.Context, puertos []lectura.Puerto, aps []lectura.AP, clientes []lectura.Cliente, mensajes []syslogred.Mensaje) ([]Hallazgo, error) {
	r := []Hallazgo{}
	anota := func(nivel, regla, objeto string, equipo *string, que, revisar string, tq, tr textos.Texto) {
		h := Hallazgo{Nivel: nivel, Regla: regla, Objeto: objeto, Equipo: equipo, Que: que, Revisar: revisar, Textos: textos.Textos{"que": tq, "revisar": tr}}
		if formaPuerto.MatchString(objeto) {
			h.Puerto = &objeto
		}
		r = append(r, h)
	}
	for _, p := range puertos {
		if p.Estado == "arriba" {
			if p.Mbps > 0 && p.Mbps < 1000 {
				anota("revisar", "puerto_lento", p.Puerto, nil, fmt.Sprintf("Enlazó a %d Mb/s en un puerto de 1 Gb/s", p.Mbps), "El cable (los 4 pares), los conectores, o si el equipo solo da esa velocidad", textos.T("hallazgo.puerto_lento.que", "mbps", p.Mbps), textos.T("hallazgo.puerto_lento.revisar"))
			}
			if p.Duplex == "half" {
				anota("problema", "half_duplex", p.Puerto, nil, "Trabaja en half duplex", "Velocidad y duplex en auto en los dos lados", textos.T("hallazgo.half_duplex.que"), textos.T("hallazgo.half_duplex.revisar"))
			}
		}
		if p.PoE != nil && (p.PoE.Estado == "falla" || p.PoE.Estado == "otra falla") {
			anota("problema", "poe_falla", p.Puerto, nil, "El switch marca falla de PoE", "El cable y el equipo que alimenta", textos.T("hallazgo.poe_falla.que"), textos.T("hallazgo.poe_falla.revisar"))
		}
	}
	dia := b.ahora() - series.Dia
	if t := b.S.TopeMACs(); t > dia { // revisión de 1.16: el detector de equipos nuevos sigue, pero va desalojando
		anota("revisar", "macs_tope", "Switch", nil, fmt.Sprintf("Se llegó al tope de %d MACs seguidas: entran las nuevas y salen las vistas hace más tiempo", series.MaxMACs),
			"Una inundación de MACs en un puerto de orilla, o un equipo que cambia de MAC sin parar", textos.T("hallazgo.macs_tope.que", "n", series.MaxMACs), textos.T("hallazgo.macs_tope.revisar"))
	}
	sumas, err := b.S.SumaPuertos(ctx, dia, b.ahora()+1)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(sumas, func(x, y series.SumaPuerto) int { return strings.Compare(x.Puerto, y.Puerto) })
	for _, x := range sumas {
		if x.Errores > 0 {
			anota("problema", "errores", x.Puerto, nil, fmt.Sprintf("%d errores de entrada en 24 h", x.Errores), "Cable o conector; interferencia", textos.T("hallazgo.errores.que", "n", x.Errores), textos.T("hallazgo.errores.revisar"))
		}
		if x.Descartes >= descartesMin {
			anota("revisar", "descartes", x.Puerto, nil, fmt.Sprintf("%d paquetes descartados al salir en 24 h", x.Descartes), "Ráfagas hacia un equipo más lento que la red", textos.T("hallazgo.descartes.que", "n", x.Descartes), textos.T("hallazgo.descartes.revisar"))
		}
	}
	if err := b.saludCaidas(ctx, anota); err != nil {
		return nil, err
	}
	if err := b.saludRadios(ctx, aps, MotivosApagado(mensajes), anota); err != nil {
		return nil, err
	}
	if err := b.saludClientes(ctx, clientes, anota); err != nil {
		return nil, err
	}
	slices.SortStableFunc(r, func(x, y Hallazgo) int { return orden[x.Nivel] - orden[y.Nivel] })
	return r, nil
}

type anotador func(nivel, regla, objeto string, equipo *string, que, revisar string, tq, tr textos.Texto)

func (b Base) saludCaidas(ctx context.Context, anota anotador) error {
	ev, err := b.S.Eventos(ctx, series.FiltroEventos{Desde: b.ahora() - 7*series.Dia, Tipos: []string{"puerto"}, Ascendente: true})
	if err != nil {
		return err
	}
	n, puertos := map[string]int{}, []string{}
	for _, e := range ev {
		if texto(e.De) == "arriba" && texto(e.A) == "abajo" {
			if n[e.Objeto]++; n[e.Objeto] == 1 {
				puertos = append(puertos, e.Objeto)
			}
		}
	}
	slices.Sort(puertos)
	for _, p := range puertos {
		if n[p] >= caidasMin {
			anota("problema", "caidas", p, nil, fmt.Sprintf("Se cayó %d veces en 7 días", n[p]), "Cable flojo, o el equipo del otro lado se reinicia o pierde luz", textos.T("hallazgo.caidas.que", "n", n[p]), textos.T("hallazgo.caidas.revisar"))
		}
	}
	return nil
}

func texto(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (b Base) saludRadios(ctx context.Context, aps []lectura.AP, motivos map[string]Motivo, anota anotador) error {
	uso, err := b.S.Promedios(ctx, "ap.*.uso_canal", b.ahora()-series.Dia)
	if err != nil {
		return err
	}
	for _, a := range aps {
		motivo, hayMotivo := motivos[strings.ReplaceAll(a.MACRadio, ":", "")]
		for _, rad := range a.Radios {
			objeto := "AP " + a.Nombre + " · " + rad.Banda
			v, hay := uso["ap."+strings.ReplaceAll(a.Nombre, ".", "-")+"."+strings.TrimSuffix(rad.Banda, " GHz")+".uso_canal"]
			equipo := idDe(b.Inv.DeAP(a.Nombre))
			switch {
			case !rad.Encendido && hayMotivo:
				anota("revisar", "radio_apagada", objeto, equipo, "La radio está apagada y el EWC avisó: "+motivo.Dicho, "El AP es de otro dominio: ver si su código de país aplica; si no, hace falta otro modelo", textos.T("hallazgo.radio_apagada.motivo_que", "motivo", motivo.Texto), textos.T("hallazgo.radio_apagada.motivo_revisar"))
			case !rad.Encendido:
				anota("revisar", "radio_apagada", objeto, equipo, "La radio está apagada", "Si la apagaste a propósito; si no, el estado del radio en el EWC", textos.T("hallazgo.radio_apagada.que"), textos.T("hallazgo.radio_apagada.revisar"))
			case hay && v >= usoCanalMax:
				est, canal := "?", "?"
				if rad.Estaciones != nil {
					est = fmt.Sprint(*rad.Estaciones)
				}
				if rad.Canal != nil {
					canal = fmt.Sprint(*rad.Canal)
				}
				pct := int(math.RoundToEven(v))
				tq := textos.T("hallazgo.canal_lleno.sin_datos_que", "pct", pct)
				if rad.Canal != nil && rad.Estaciones != nil {
					tq = textos.T("hallazgo.canal_lleno.que", "canal", *rad.Canal, "pct", pct, "n", *rad.Estaciones)
				}
				anota("revisar", "canal_lleno", objeto, equipo, fmt.Sprintf("El canal %s está ocupado %.0f %% (promedio de 24 h), con %s equipos ahora", canal, v, est), "Vecinos o aparatos en ese canal; probar otro", tq, textos.T("hallazgo.canal_lleno.revisar"))
			}
		}
	}
	return nil
}

func (b Base) saludClientes(ctx context.Context, clientes []lectura.Cliente, anota anotador) error {
	de := func(mac string) *string { return idDe(b.Inv.DeMAC(mac)) }
	otra, err := b.S.EnBandaRapida(ctx, b.ahora()-7*series.Dia)
	if err != nil {
		return err
	}
	for _, c := range clientes {
		if c.BandaSabida() == "2.4 GHz" && otra[c.MAC] {
			anota("info", "pegado_24", c.MAC, de(c.MAC), fmt.Sprintf("Está en 2.4 GHz (SSID %s) y esta semana usó una banda más rápida", c.SSID), "A qué red se conecta solo", textos.T("hallazgo.pegado_24.que", "ssid", c.SSID), textos.T("hallazgo.pegado_24.revisar"))
		}
	}
	senales, err := b.S.Senales(ctx, b.ahora()-series.Dia)
	if err != nil {
		return err
	}
	for _, x := range senales {
		if x.Segundos >= minConectado && x.Prom < senalMala {
			anota("revisar", "mala_senal", x.MAC, de(x.MAC), fmt.Sprintf("Señal promedio de %.0f dBm en 24 h", math.RoundToEven(x.Prom)), "Su lugar o la cobertura del AP más cercano", textos.T("hallazgo.mala_senal.que", "dbm", int(math.RoundToEven(x.Prom))), textos.T("hallazgo.mala_senal.revisar"))
		}
	}
	ev, err := b.S.Eventos(ctx, series.FiltroEventos{Desde: b.ahora() - series.Dia, Tipos: []string{"roaming", "desconecta"}})
	if err != nil {
		return err
	}
	saltos, salidas := map[string]int{}, map[string]int{}
	var macs []string
	for _, e := range ev {
		if saltos[e.Objeto]+salidas[e.Objeto] == 0 {
			macs = append(macs, e.Objeto)
		}
		if e.Tipo == "roaming" {
			saltos[e.Objeto]++
		} else {
			salidas[e.Objeto]++
		}
	}
	fijos := b.Inv.Fijos()
	slices.Sort(macs)
	for _, m := range macs {
		tope, sufijo := saltosOtro, ""
		if fijos[m] != nil {
			tope, sufijo = saltosFijo, " y es un equipo fijo"
		}
		tq := textos.T("hallazgo.saltos.que", "n", saltos[m])
		if sufijo != "" {
			tq = textos.T("hallazgo.saltos.fijo_que", "n", saltos[m])
		}
		if saltos[m] >= tope {
			anota("revisar", "saltos", m, de(m), fmt.Sprintf("Cambió de AP %d veces en 24 h%s", saltos[m], sufijo), "Está a media distancia entre dos APs", tq, textos.T("hallazgo.saltos.revisar"))
		}
		if salidas[m] >= reconexiones {
			anota("revisar", "reconexiones", m, de(m), fmt.Sprintf("Se desconectó %d veces en 24 h", salidas[m]), "Ahorro de energía del equipo (normal en algunos) o falla de Wi-Fi", textos.T("hallazgo.reconexiones.que", "n", salidas[m]), textos.T("hallazgo.reconexiones.revisar"))
		}
	}
	return nil
}
