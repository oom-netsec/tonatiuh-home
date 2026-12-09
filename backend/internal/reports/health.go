package reports

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/syslogd"
	"tonatiuh/backend/internal/texts"
)

const (
	minOutages     = 2    // en 7 días: una sola puede ser alguien que desconectó el cable
	discardsPerMin = 1000 // en 24 h
	maxChannelUse  = 50   // % promedio en 24 h
	badSignal      = -75  // dBm promedio en 24 h
	minConnected   = 30 * 60
	fixedJumps     = 3 // en 24 h: un equipo que no se mueve
	otherJumps     = 15
	reconnections  = 10
)

// PatronDominio es lo que se busca en el syslog para explicar una radio apagada.
const DomainPattern = "regulatory domain"

var domain = regexp.MustCompile(`AP: (\S+) : country code \((\w+)\) and regulatory domain \((\S+)\) mismatch`)

// Hallazgo de salud.
type Finding struct {
	Level, Rule, Object string
	Device, Port        *string
	What, Review        string
	Texts               texts.Texts
}

var portShape = regexp.MustCompile(`^Gi\d+/\d+$`)

var order = map[string]int{"problema": 0, "revisar": 1, "info": 2}

// Motivo de una radio apagada.
type Reason struct {
	Said string
	Text texts.Text
}

// MotivosApagado: radio apagada por dominio regulatorio, por MAC de radio sin separadores.
func OffReasons(messages []syslogd.Message) map[string]Reason {
	r := map[string]Reason{}
	for _, m := range messages {
		if x := domain.FindStringSubmatch(m.Text); x != nil {
			r[strings.ReplaceAll(x[1], ".", "")] = Reason{fmt.Sprintf("país %s y dominio regulatorio (%s) del AP no coinciden", x[2], x[3]), texts.T("radio.dominio", "pais", x[2], "dominio", x[3])}
		}
	}
	return r
}

// Salud: reglas simples sobre lo que ya se guarda. Los problemas primero.
func (b Base) Health(ctx context.Context, ports []reading.Port, aps []reading.AP, clients []reading.Client, messages []syslogd.Message) ([]Finding, error) {
	r := []Finding{}
	records := func(level, rule, object string, device *string, what, review string, tq, tr texts.Text) {
		h := Finding{Level: level, Rule: rule, Object: object, Device: device, What: what, Review: review, Texts: texts.Texts{"que": tq, "revisar": tr}}
		if portShape.MatchString(object) {
			h.Port = &object
		}
		r = append(r, h)
	}
	for _, p := range ports {
		if p.State == "arriba" {
			if p.Mbps > 0 && p.Mbps < 1000 {
				records("revisar", "puerto_lento", p.Port, nil, fmt.Sprintf("Enlazó a %d Mb/s en un puerto de 1 Gb/s", p.Mbps), "El cable (los 4 pares), los conectores, o si el equipo solo da esa velocidad", texts.T("hallazgo.puerto_lento.que", "mbps", p.Mbps), texts.T("hallazgo.puerto_lento.revisar"))
			}
			if p.Duplex == "half" {
				records("problema", "half_duplex", p.Port, nil, "Trabaja en half duplex", "Velocidad y duplex en auto en los dos lados", texts.T("hallazgo.half_duplex.que"), texts.T("hallazgo.half_duplex.revisar"))
			}
		}
		if p.PoE != nil && (p.PoE.State == "falla" || p.PoE.State == "otra falla") {
			records("problema", "poe_falla", p.Port, nil, "El switch marca falla de PoE", "El cable y el equipo que alimenta", texts.T("hallazgo.poe_falla.que"), texts.T("hallazgo.poe_falla.revisar"))
		}
	}
	day := b.now() - series.Day
	if t := b.S.MACsLimit(); t > day { //: el detector de equipos nuevos sigue, pero va desalojando
		records("revisar", "macs_tope", "Switch", nil, fmt.Sprintf("Se llegó al tope de %d MACs seguidas: entran las nuevas y salen las vistas hace más tiempo", series.MaxMACs),
			"Una inundación de MACs en un puerto de orilla, o un equipo que cambia de MAC sin parar", texts.T("hallazgo.macs_tope.que", "n", series.MaxMACs), texts.T("hallazgo.macs_tope.revisar"))
	}
	sums, err := b.S.PortsSum(ctx, day, b.now()+1)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(sums, func(x, and series.PortSum) int { return strings.Compare(x.Port, and.Port) })
	for _, x := range sums {
		if x.Errors > 0 {
			records("problema", "errores", x.Port, nil, fmt.Sprintf("%d errores de entrada en 24 h", x.Errors), "Cable o conector; interferencia", texts.T("hallazgo.errores.que", "n", x.Errors), texts.T("hallazgo.errores.revisar"))
		}
		if x.Discards >= discardsPerMin {
			records("revisar", "descartes", x.Port, nil, fmt.Sprintf("%d paquetes descartados al salir en 24 h", x.Discards), "Ráfagas hacia un equipo más lento que la red", texts.T("hallazgo.descartes.que", "n", x.Discards), texts.T("hallazgo.descartes.revisar"))
		}
	}
	if err := b.outagesHealth(ctx, records); err != nil {
		return nil, err
	}
	if err := b.radiosHealth(ctx, aps, OffReasons(messages), records); err != nil {
		return nil, err
	}
	if err := b.clientsHealth(ctx, clients, records); err != nil {
		return nil, err
	}
	slices.SortStableFunc(r, func(x, and Finding) int { return order[x.Level] - order[and.Level] })
	return r, nil
}

type recorder func(level, rule, object string, device *string, what, review string, tq, tr texts.Text)

func (b Base) outagesHealth(ctx context.Context, records recorder) error {
	ev, err := b.S.Events(ctx, series.EventsFilter{Since: b.now() - 7*series.Day, Types: []string{"puerto"}, Ascending: true})
	if err != nil {
		return err
	}
	n, ports := map[string]int{}, []string{}
	for _, e := range ev {
		if text(e.De) == "arriba" && text(e.A) == "abajo" {
			if n[e.Object]++; n[e.Object] == 1 {
				ports = append(ports, e.Object)
			}
		}
	}
	slices.Sort(ports)
	for _, p := range ports {
		if n[p] >= minOutages {
			records("problema", "caidas", p, nil, fmt.Sprintf("Se cayó %d veces en 7 días", n[p]), "Cable flojo, o el equipo del otro lado se reinicia o pierde luz", texts.T("hallazgo.caidas.que", "n", n[p]), texts.T("hallazgo.caidas.revisar"))
		}
	}
	return nil
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (b Base) radiosHealth(ctx context.Context, aps []reading.AP, reasons map[string]Reason, records recorder) error {
	use, err := b.S.Averages(ctx, "ap.*.uso_canal", b.now()-series.Day)
	if err != nil {
		return err
	}
	for _, a := range aps {
		reason, hasReason := reasons[strings.ReplaceAll(a.MACRadio, ":", "")]
		for _, rad := range a.Radios {
			object := "AP " + a.Name + " · " + rad.Band
			v, there := use["ap."+strings.ReplaceAll(a.Name, ".", "-")+"."+strings.TrimSuffix(rad.Band, " GHz")+".uso_canal"]
			device := idOf(b.Inv.FromAP(a.Name))
			switch {
			case !rad.On && hasReason:
				records("revisar", "radio_apagada", object, device, "La radio está apagada y el EWC avisó: "+reason.Said, "El AP es de otro dominio: ver si su código de país aplica; si no, hace falta otro modelo", texts.T("hallazgo.radio_apagada.motivo_que", "motivo", reason.Text), texts.T("hallazgo.radio_apagada.motivo_revisar"))
			case !rad.On:
				records("revisar", "radio_apagada", object, device, "La radio está apagada", "Si la apagaste a propósito; si no, el estado del radio en el EWC", texts.T("hallazgo.radio_apagada.que"), texts.T("hallazgo.radio_apagada.revisar"))
			case there && v >= maxChannelUse:
				est, channel := "?", "?"
				if rad.Stations != nil {
					est = fmt.Sprint(*rad.Stations)
				}
				if rad.Channel != nil {
					channel = fmt.Sprint(*rad.Channel)
				}
				pct := int(math.RoundToEven(v))
				tq := texts.T("hallazgo.canal_lleno.sin_datos_que", "pct", pct)
				if rad.Channel != nil && rad.Stations != nil {
					tq = texts.T("hallazgo.canal_lleno.que", "canal", *rad.Channel, "pct", pct, "n", *rad.Stations)
				}
				records("revisar", "canal_lleno", object, device, fmt.Sprintf("El canal %s está ocupado %.0f %% (promedio de 24 h), con %s equipos ahora", channel, v, est), "Vecinos o aparatos en ese canal; probar otro", tq, texts.T("hallazgo.canal_lleno.revisar"))
			}
		}
	}
	return nil
}

func (b Base) clientsHealth(ctx context.Context, clients []reading.Client, records recorder) error {
	de := func(mac string) *string { return idOf(b.Inv.FromMAC(mac)) }
	other, err := b.S.InFastBand(ctx, b.now()-7*series.Day)
	if err != nil {
		return err
	}
	for _, c := range clients {
		if c.KnownBand() == "2.4 GHz" && other[c.MAC] {
			records("info", "pegado_24", c.MAC, de(c.MAC), fmt.Sprintf("Está en 2.4 GHz (SSID %s) y esta semana usó una banda más rápida", c.SSID), "A qué red se conecta solo", texts.T("hallazgo.pegado_24.que", "ssid", c.SSID), texts.T("hallazgo.pegado_24.revisar"))
		}
	}
	signals, err := b.S.Signals(ctx, b.now()-series.Day)
	if err != nil {
		return err
	}
	for _, x := range signals {
		if x.Seconds >= minConnected && x.Avg < badSignal {
			records("revisar", "mala_senal", x.MAC, de(x.MAC), fmt.Sprintf("Señal promedio de %.0f dBm en 24 h", math.RoundToEven(x.Avg)), "Su lugar o la cobertura del AP más cercano", texts.T("hallazgo.mala_senal.que", "dbm", int(math.RoundToEven(x.Avg))), texts.T("hallazgo.mala_senal.revisar"))
		}
	}
	ev, err := b.S.Events(ctx, series.EventsFilter{Since: b.now() - series.Day, Types: []string{"roaming", "desconecta"}})
	if err != nil {
		return err
	}
	jumps, exits := map[string]int{}, map[string]int{}
	var macs []string
	for _, e := range ev {
		if jumps[e.Object]+exits[e.Object] == 0 {
			macs = append(macs, e.Object)
		}
		if e.Type == "roaming" {
			jumps[e.Object]++
		} else {
			exits[e.Object]++
		}
	}
	fixed := b.Inv.Fixed()
	slices.Sort(macs)
	for _, m := range macs {
		limit, suffix := otherJumps, ""
		if fixed[m] != nil {
			limit, suffix = fixedJumps, " y es un equipo fijo"
		}
		tq := texts.T("hallazgo.saltos.que", "n", jumps[m])
		if suffix != "" {
			tq = texts.T("hallazgo.saltos.fijo_que", "n", jumps[m])
		}
		if jumps[m] >= limit {
			records("revisar", "saltos", m, de(m), fmt.Sprintf("Cambió de AP %d veces en 24 h%s", jumps[m], suffix), "Está a media distancia entre dos APs", tq, texts.T("hallazgo.saltos.revisar"))
		}
		if exits[m] >= reconnections {
			records("revisar", "reconexiones", m, de(m), fmt.Sprintf("Se desconectó %d veces en 24 h", exits[m]), "Ahorro de energía del equipo (normal en algunos) o falla de Wi-Fi", texts.T("hallazgo.reconexiones.que", "n", exits[m]), texts.T("hallazgo.reconexiones.revisar"))
		}
	}
	return nil
}
