package server

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/blocks"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/texts"
)

const maxReason = 100

// deLaRed: lo que nunca se bloquea por ser parte de ella, además de los intocables del ejecutor.
var network = []string{"internet", "modem", "switch", "controlador", "ap", "router"}

// avisoBloqueo lo que se dice de lo que no alcanza.
type blockWarning struct {
	said string
	t    texts.Text
}

func byWarning(l []blockWarning) (said []string, tt texts.Texts) {
	said, tt = []string{}, texts.Texts{}
	for i, a := range l {
		said, tt["avisos."+strconv.Itoa(i)] = append(said, a.said), a.t
	}
	return said, tt
}

func rotatingWarning() blockWarning {
	return blockWarning{"Un aparato que cambia de MAC puede volver a entrar con otra", texts.T("bloqueo.aviso.mac_rotatoria")}
}

// avisosBloqueo generales, siempre a la vista.
func (s *Server) blockNotices() []blockWarning {
	l := []blockWarning{{"Nunca se guarda en el controlador: si se reinicia, puede perderse", texts.T("bloqueo.aviso.reinicio")},
		{"Solo alcanza a los AP de este controlador: no a lo que entra por cable o por otro router", texts.T("bloqueo.aviso.alcance")}}
	var others []string
	for _, e := range s.Inventory.Snapshot().Current() {
		if e.Type == "router" {
			others = append(others, e.Name)
		}
	}
	if len(others) > 0 {
		l = append(l, blockWarning{"No alcanza a lo que entra por " + strings.Join(others, ", "), texts.T("bloqueo.aviso.otros", "nombres", others)})
	}
	return append(l, rotatingWarning())
}

// entraPor dónde se ve ahora esa MAC. Detrás de un AP que no la lista, no se sabe.
func (s *Server) entersBy(mac string) (por, name string) {
	f, t := s.LiveHub.Snapshot(), s.c.Now()
	if t.Sub(f.ReadWiFi) <= whileAgo {
		for _, c := range f.Clients() {
			if c.MAC == mac {
				return "controlador", c.AP
			}
		}
	}
	if f.Switch == nil || t.Sub(f.ReadSwitch) > whileAgo {
		return "no_se_sabe", ""
	}
	inv := s.Inventory.Snapshot()
	for _, p := range f.Ports() {
		if !slices.ContainsFunc(p.MACs, func(m reading.MACPort) bool { return m.MAC == mac }) {
			continue
		}
		for _, m := range p.MACs {
			if e := inv.FromMAC(m.MAC); e != nil && m.MAC != mac {
				switch e.Type {
				case "router":
					return "otro_router", e.Name
				case "ap", "controlador", "switch", "modem":
					return "no_se_sabe", ""
				}
			}
		}
		return "cable", p.Port
	}
	return "no_se_sabe", ""
}

// avisosDe esa MAC. propia: se sabe cuál es el aparato de quien pide.
func noticesOf(mac, enters, por string, own bool) (l []blockWarning) {
	if reading.PrivateMAC(mac) {
		l = append(l, rotatingWarning())
	}
	if enters == "otro_router" || enters == "cable" {
		l = append(l, blockWarning{"Ahora entra por " + por + ": bloquearlo no lo saca de ahí", texts.T("bloqueo.aviso.no_llega", "por", por)})
	}
	if !own {
		l = append(l, blockWarning{"No se sabe cuál es tu aparato: comprueba que no sea este", texts.T("bloqueo.aviso.desde")})
	}
	return l
}

// deIP: las MAC que tienen esa dirección ahora.
func (s *Server) fromIP(ip string) (l []string) {
	r, _ := s.ipsNow()
	for m, ips := range r {
		if slices.Contains(ips, ip) {
			l = append(l, m)
		}
	}
	for _, e := range s.Inventory.Snapshot().Current() { // y la que la tiene fija, aunque no se vea
		for _, i := range e.Interfaces {
			if i.MAC != nil && i.ExpectedIP != nil && *i.ExpectedIP == ip {
				l = append(l, *i.MAC)
			}
		}
	}
	return l
}

func reasonOf(err error) (*string, texts.Texts) {
	f := fault.De(err)
	if f == nil || f.Text == nil {
		f = fault.NotAvailable("ejecutor", "El ejecutor no contesta").T("error.ejecutor.no_contesta")
	}
	return &f.Message, texts.Texts{"motivoNo": *f.Text}
}

// vistaEnWifi alguna vez, hasta donde llega la historia.
func (s *Server) seenInWifi(ctx context.Context, mac string) (bool, error) {
	if v, there := s.Series.SeenAll()[mac]; there && strings.HasPrefix(v.Where, "AP ") {
		return true, nil
	}
	if slices.ContainsFunc(s.LiveHub.Snapshot().Clients(), func(c reading.Client) bool { return c.MAC == mac }) {
		return true, nil
	}
	days := 90
	x, err := s.history(ctx, []string{mac}, &days)
	delete(x.ByAp, reading.APTplink) // Lo del TP-Link no es del controlador
	return err == nil && len(x.ByAp) > 0, err
}

// soloTplink: el controlador no lo ve ahora, y lo ve el TP-Link o lo último que lo vio fue el TP-Link (aunque el TP-Link lleve rato
// sin leerse).
func (s *Server) tplinkOnly(mac string) bool {
	f := s.LiveHub.Snapshot()
	if s.c.Now().Sub(f.ReadWiFi) <= whileAgo && slices.ContainsFunc(f.Clients(), func(c reading.Client) bool { return c.MAC == mac }) {
		return false
	}
	if f.Tplink != nil && s.c.Now().Sub(f.TplinkRead) <= 2*everyTplink && slices.ContainsFunc(f.Tplink.Clients, func(c reading.TplinkClient) bool { return c.MAC == mac }) {
		return true
	}
	v, there := s.Series.Seen(mac)
	return there && v.Where == reading.ViaTplink
}

func (s *Server) isNetwork(mac string) error {
	if e := s.Inventory.Snapshot().FromMAC(mac); e != nil && slices.Contains(network, e.Type) {
		return fault.Forbidden("de_la_red", "«%s» es parte de la red: no se bloquea", e.Name).T("error.bloqueo.de_la_red", "nombre", e.Name)
	}
	for _, a := range s.LiveHub.Snapshot().APs() {
		if a.MACRadio == mac {
			return fault.Forbidden("de_la_red", "«%s» es parte de la red: no se bloquea", a.Name).T("error.bloqueo.de_la_red", "nombre", a.Name)
		}
	}
	return nil
}

func wifiReason(state string) (*string, *texts.Text) {
	di := func(m, t string) (*string, *texts.Text) { x := texts.T(t); return &m, &x }
	switch state {
	case orders.ReadyWifi:
		return nil, nil
	case orders.NotConfiguredWifi:
		return di("Bloquear en el Wi-Fi no está configurado en el ejecutor", "error.bloqueo.no_configurado")
	case orders.FingerprintWifi:
		return di("La huella SSH del controlador no es la guardada: no se le manda nada", "error.controlador.huella")
	case orders.KeyWifi:
		return di("El controlador no aceptó la llave de Tonatiuh", "error.controlador.llave")
	case orders.RejectsWifi:
		return di("El controlador rechazó la orden", "error.controlador.rechaza")
	case orders.UnreadableWifi:
		return di("El controlador contestó algo que Tonatiuh no reconoce", "error.controlador.ilegible")
	}
	return di("El controlador Wi-Fi no contesta", "error.controlador.no_contesta")
}

// CambioBloqueo en la forma del contrato (también sale por el flujo en vivo).
func (s *Server) BlockChange(c blocks.Change) (api.WifiBlockChange, error) {
	return pass[api.WifiBlockChange](map[string]any{"id": c.ID, "accion": c.Action, "mac": c.MAC, "nombre": c.Name, "fase": c.Phase, "paso": text(c.Step), "quedo": text(c.Remained), "sesion": text(c.Session), "detalle": c.Detail,
		"inicio": c.Start, "fin": c.End, "duraS": lasts0(c.LastsS), "quien": text(c.Who), "textos": inAPI(c.Texts)})
}

func lasts0(n int) *int {
	if n <= 0 {
		return nil
	}
	return &n
}

func (s *Server) WifiBlocks(ctx context.Context, _ api.WifiBlocksRequestObject) (api.WifiBlocksResponseObject, error) {
	w, err := s.Blocks.Recent(ctx)
	if err != nil {
		return nil, err
	}
	done, err := s.Blocks.All(ctx)
	if err != nil {
		return nil, err
	}
	inv := s.Inventory.Snapshot()
	r := api.WifiBlocks200JSONResponse{State: api.WifiBlocksState(w.State), Missing: []api.WifiBlocksMissing{}, Read: w.Read}
	for _, f := range w.Missing {
		r.Missing = append(r.Missing, api.WifiBlocksMissing(f))
	}
	said, tt := byWarning(s.blockNotices())
	m, t := wifiReason(w.State)
	if r.Notices, r.Reason = said, m; t != nil {
		tt["motivo"] = *t
	}
	r.Texts = inAPI(tt)
	r.PerHour.Max, r.PerHour.Remain, r.PerHour.Free = w.Max, w.Remain, w.Free
	if w.Untouchables != nil {
		l := []api.UntouchableWifiClient{}
		for _, x := range *w.Untouchables {
			l = append(l, api.UntouchableWifiClient{Mac: x.MAC, Device: deviceId(inv.FromMAC(x.MAC)), Name: cmp.Or(inv.Name(x.MAC), x.Name, x.Why), Why: x.Why})
		}
		r.Untouchables = &l
	}
	if w.Excluded != nil {
		l := []api.WifiBlock{}
		for _, x := range *w.Excluded {
			b := api.WifiBlock{Mac: x.MAC, Name: text(inv.Name(x.MAC)), Device: deviceId(inv.FromMAC(x.MAC)), PrivateMac: reading.PrivateMAC(x.MAC), Type: api.WifiBlockType(x.Type), Brand: x.Brand, Can: x.Type == orders.HandToWifi}
			i := slices.IndexFunc(done, func(c blocks.Change) bool { // la marca sola no basta: tiene que ser de esa MAC y de un bloqueo
				return c.Action == orders.BlockClient && c.MAC == x.MAC && orders.Brand(c.ID) == x.Brand
			})
			if i >= 0 {
				b.Who, b.Since, b.Reason = &done[i].Who, done[i].End, text(done[i].Reason)
			}
			if !b.Can {
				not := fault.Conflict("no_reconoce", "No se sabe por qué está excluida: quítala en el controlador").T("error.bloqueo.no_reconoce")
				if x.Type == orders.ControllerWifi {
					not = fault.Conflict("del_controlador", "La excluyó el controlador por su cuenta: él la quita").T("error.bloqueo.del_controlador")
				}
				var tt texts.Texts
				b.WhyNot, tt = reasonOf(not)
				b.Texts = inAPI(tt)
			}
			l = append(l, b)
		}
		r.Blocked = &l
	}
	for i := range done {
		c, err := s.BlockChange(done[i])
		if err != nil {
			return nil, err
		}
		switch {
		case done[i].Phase == orders.InProgress && r.InProgress == nil:
			r.InProgress = &c
		case done[i].Phase != orders.InProgress && r.Last == nil:
			r.Last = &c
		}
	}
	return r, nil
}

func (s *Server) WifiBlockChange(ctx context.Context, q api.WifiBlockChangeRequestObject) (api.WifiBlockChangeResponseObject, error) {
	c, err := s.Blocks.One(ctx, q.Change.String())
	if err != nil {
		return nil, err
	}
	r, err := s.BlockChange(c)
	return api.WifiBlockChange200JSONResponse(r), err
}

// puedeBloquear lo que sabe el núcleo: de quién es, si es de la red y si es el de quien pide.
func (s *Server) canBlock(mac, ip string) (own bool, err error) {
	if err := s.isNetwork(mac); err != nil {
		return true, err
	}
	l := s.fromIP(ip)
	if slices.Contains(l, mac) {
		return true, fault.Forbidden("propio", "Es el aparato desde el que lo pides: te cortarías a ti mismo").T("error.bloqueo.propio")
	}
	return len(l) > 0, nil
}

func (s *Server) CanBlock(ctx context.Context, q api.CanBlockRequestObject) (api.CanBlockResponseObject, error) {
	mac := q.Mac
	if e := s.Inventory.Snapshot().FromMAC(mac); e == nil {
		if _, there := s.Series.SeenAll()[mac]; !there {
			return nil, fault.NotFound("Eso nunca se ha visto en la red").T("error.equipo.nunca_visto")
		}
	}
	w, err := s.Blocks.Recent(ctx)
	if err != nil {
		return nil, err
	}
	inv := s.Inventory.Snapshot()
	enters, por := s.entersBy(mac)
	r := api.CanBlock200JSONResponse{Mac: mac, Name: text(inv.Name(mac)), Device: deviceId(inv.FromMAC(mac)), PrivateMac: reading.PrivateMAC(mac), EntersVia: api.CanBlockEntersVia(enters), Via: text(por)}
	own, errN := s.canBlock(mac, de(ctx).ip)
	said, tt := byWarning(noticesOf(mac, enters, por, own))
	r.Notices = said
	i := -1
	if w.Excluded != nil {
		i = slices.IndexFunc(*w.Excluded, func(x orders.Excluded) bool { return x.MAC == mac })
		yes := i >= 0 && (*w.Excluded)[i].Type != orders.ControllerWifi
		if i < 0 || (*w.Excluded)[i].Type != orders.NotKnowsWifi {
			r.Blocked = &yes
		}
	}
	seen, err := s.seenInWifi(ctx, mac)
	if err != nil {
		return nil, err
	}
	not := func() error {
		if m, t := wifiReason(w.State); t != nil {
			return &fault.Failed{Message: *m, Text: t}
		}
		if w.Untouchables == nil {
			return fault.NotAvailable("ejecutor", "La lista de intocables no sirve (%s): no se toca nada", w.NotReason).T("error.bloqueo.intocables", "motivo", w.NotReason)
		}
		if j := slices.IndexFunc(*w.Untouchables, func(x orders.Untouchable) bool { return x.MAC == mac }); j >= 0 {
			n := cmp.Or(inv.Name(mac), (*w.Untouchables)[j].Name, (*w.Untouchables)[j].Why)
			return fault.Forbidden("intocable", "«%s» (%s) es intocable: no se bloquea", n, mac).T("error.bloqueo.intocable", "mac", mac, "nombre", n)
		}
		switch {
		case !oneMac(mac):
			return fault.Invalid("mac", "Esa MAC no es de un solo aparato: no se puede bloquear").T("error.bloqueo.mac")
		case errN != nil:
			return errN
		case !seen:
			return fault.NotFound("%s no se ha visto en el Wi-Fi", mac).T("error.bloqueo.no_visto", "mac", mac)
		case i >= 0 && (r.Blocked == nil || *r.Blocked):
			return fault.Conflict("ya", "%s ya está bloqueada", mac).T("error.bloqueo.ya", "mac", mac)
		case w.Remain != nil && *w.Remain == 0 && w.Free != nil:
			return fault.TooMany("A lo más %d bloqueos por hora; el siguiente, desde %s", w.Max, w.Free).T("error.bloqueo.tope", "n", w.Max, "libre", *w.Free)
		}
		return nil
	}()
	if r.Can = not == nil; not != nil {
		m, t := reasonOf(not)
		r.WhyNot, tt["motivoNo"] = m, t["motivoNo"]
	}
	if len(tt) > 0 {
		r.Texts = inAPI(tt)
	}
	return r, nil
}

// macDeUno: ni de difusión, ni multicast, ni ceros.
func oneMac(mac string) bool {
	n, err := strconv.ParseUint(mac[:min(2, len(mac))], 16, 8)
	return err == nil && reading.ValidMAC(mac) && n&1 == 0 && mac != "00:00:00:00:00:00"
}

func validReason(m string) bool {
	return m != "" && utf8.ValidString(m) && utf8.RuneCountInString(m) <= maxReason && strings.IndexFunc(m, unicode.IsControl) < 0
}

func (s *Server) ChangeWifiBlock(ctx context.Context, q api.ChangeWifiBlockRequestObject) (api.ChangeWifiBlockResponseObject, error) {
	p, x := de(ctx), q.Body
	b := orders.Block{Action: string(x.Action), MAC: x.Mac, PIN: q.Params.XPin, Origin: p.ip, Confirmed: or(x.Confirmed, false)}
	reason := strings.TrimSpace(or(x.Reason, ""))
	c, err := func() (blocks.Change, error) {
		// Lo primero, haya o no bloqueos en el servidor: el controlador no lo ve y bloquearlo ahí no lo saca del TP-Link
		if b.Action == orders.BlockClient && s.tplinkOnly(b.MAC) {
			return blocks.Change{}, fault.Conflict("mac", "Solo se puede bloquear lo que ve el controlador Cisco; ese aparato está en el TP-Link").T("error.bloqueo.solo_cisco")
		}
		// si no está puesto, no se mira nada más ni se gasta el PIN
		w, err := s.Blocks.View(ctx, false)
		if err != nil {
			return blocks.Change{}, err
		}
		if w.State == orders.NotConfiguredWifi {
			return blocks.Change{}, fault.NotAvailable("ejecutor", "Bloquear en el Wi-Fi no está configurado en el ejecutor").T("error.bloqueo.no_configurado").With(map[string]any{"motivo": "no_configurado"})
		}
		if b.Action == orders.BlockClient && !validReason(reason) || reason != "" && !validReason(reason) {
			return blocks.Change{}, fault.Invalid("motivo", "Motivo: de 1 a %d caracteres, sin caracteres de control", maxReason).T("error.bloqueo.motivo", "n", maxReason)
		}
		if !oneMac(b.MAC) {
			return blocks.Change{}, fault.Invalid("mac", "Esa MAC no es de un solo aparato: no se puede bloquear").T("error.bloqueo.mac")
		}
		name := text(s.Inventory.Snapshot().Name(b.MAC))
		if or(name, "") != or(x.Name, "") {
			return blocks.Change{}, fault.Conflict("nombre", "Su nombre ya no es ese: vuelve a mirar a quién es").T("error.bloqueo.nombre").With(map[string]any{"actual": name})
		}
		var notices []blockWarning
		if b.Action == orders.BlockClient {
			own, err := s.canBlock(b.MAC, p.ip)
			if err != nil {
				return blocks.Change{}, err
			}
			if seen, err := s.seenInWifi(ctx, b.MAC); err != nil || !seen {
				return blocks.Change{}, errors.Join(err, fault.NotFound("%s no se ha visto en el Wi-Fi", b.MAC).T("error.bloqueo.no_visto", "mac", b.MAC))
			}
			enters, por := s.entersBy(b.MAC)
			notices = noticesOf(b.MAC, enters, por, own)
		}
		c, err := s.Blocks.Change(ctx, b, name, reason, p.ses.User)
		if f := fault.De(err); f != nil && f.HTTP == 428 {
			said, tt := byWarning(notices)
			err = f.With(map[string]any{"nombre": name, "mac": b.MAC, "avisos": said, "textos": inAPI(tt)})
		}
		return c, err
	}()
	if err != nil {
		if f := fault.De(err); f != nil && f.Detail["motivo"] != "no_configurado" && f.Detail["cambio"] == nil { // todo intento queda en la bitácora
			err = errors.Join(err, s.Actions.RecordRejection(ctx, err, p.ses.User, p.ip, "wifi: "+b.Action, b.MAC))
		}
		return nil, err
	}
	r, err := s.BlockChange(c)
	return api.ChangeWifiBlock202JSONResponse(r), err
}
