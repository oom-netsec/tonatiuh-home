package servidor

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
	"tonatiuh/backend/internal/bloqueos"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/textos"
)

const maxMotivo = 100

// deLaRed: lo que nunca se bloquea por ser parte de ella, además de los intocables del ejecutor.
var deLaRed = []string{"internet", "modem", "switch", "controlador", "ap", "router"}

// avisoBloqueo lo que se dice de lo que no alcanza.
type avisoBloqueo struct {
	dicho string
	t     textos.Texto
}

func porAviso(l []avisoBloqueo) (dichos []string, tt textos.Textos) {
	dichos, tt = []string{}, textos.Textos{}
	for i, a := range l {
		dichos, tt["avisos."+strconv.Itoa(i)] = append(dichos, a.dicho), a.t
	}
	return dichos, tt
}

func avisoRotatoria() avisoBloqueo {
	return avisoBloqueo{"Un aparato que cambia de MAC puede volver a entrar con otra", textos.T("bloqueo.aviso.mac_rotatoria")}
}

// avisosBloqueo generales, siempre a la vista.
func (s *Servidor) avisosBloqueo() []avisoBloqueo {
	l := []avisoBloqueo{{"Nunca se guarda en el controlador: si se reinicia, puede perderse", textos.T("bloqueo.aviso.reinicio")},
		{"Solo alcanza a los AP de este controlador: no a lo que entra por cable o por otro router", textos.T("bloqueo.aviso.alcance")}}
	var otros []string
	for _, e := range s.Inventario.Foto().Vigentes() {
		if e.Tipo == "router" {
			otros = append(otros, e.Nombre)
		}
	}
	if len(otros) > 0 {
		l = append(l, avisoBloqueo{"No alcanza a lo que entra por " + strings.Join(otros, ", "), textos.T("bloqueo.aviso.otros", "nombres", otros)})
	}
	return append(l, avisoRotatoria())
}

// entraPor dónde se ve ahora esa MAC. Detrás de un AP que no la lista, no se sabe.
func (s *Servidor) entraPor(mac string) (por, nombre string) {
	f, t := s.Vivo.Foto(), s.c.Ahora()
	if t.Sub(f.WiFiLeido) <= haceRato {
		for _, c := range f.Clientes() {
			if c.MAC == mac {
				return "controlador", c.AP
			}
		}
	}
	if f.Switch == nil || t.Sub(f.SwitchLeido) > haceRato {
		return "no_se_sabe", ""
	}
	inv := s.Inventario.Foto()
	for _, p := range f.Puertos() {
		if !slices.ContainsFunc(p.MACs, func(m lectura.MACPuerto) bool { return m.MAC == mac }) {
			continue
		}
		for _, m := range p.MACs {
			if e := inv.DeMAC(m.MAC); e != nil && m.MAC != mac {
				switch e.Tipo {
				case "router":
					return "otro_router", e.Nombre
				case "ap", "controlador", "switch", "modem":
					return "no_se_sabe", ""
				}
			}
		}
		return "cable", p.Puerto
	}
	return "no_se_sabe", ""
}

// avisosDe esa MAC. propia: se sabe cuál es el aparato de quien pide.
func avisosDe(mac, entra, por string, propia bool) (l []avisoBloqueo) {
	if lectura.MACPrivada(mac) {
		l = append(l, avisoRotatoria())
	}
	if entra == "otro_router" || entra == "cable" {
		l = append(l, avisoBloqueo{"Ahora entra por " + por + ": bloquearlo no lo saca de ahí", textos.T("bloqueo.aviso.no_llega", "por", por)})
	}
	if !propia {
		l = append(l, avisoBloqueo{"No se sabe cuál es tu aparato: comprueba que no sea este", textos.T("bloqueo.aviso.desde")})
	}
	return l
}

// deIP: las MAC que tienen esa dirección ahora.
func (s *Servidor) deIP(ip string) (l []string) {
	r, _ := s.ipsAhora()
	for m, ips := range r {
		if slices.Contains(ips, ip) {
			l = append(l, m)
		}
	}
	for _, e := range s.Inventario.Foto().Vigentes() { // y la que la tiene fija, aunque no se vea
		for _, i := range e.Interfaces {
			if i.MAC != nil && i.IPEsperada != nil && *i.IPEsperada == ip {
				l = append(l, *i.MAC)
			}
		}
	}
	return l
}

func motivoDe(err error) (*string, textos.Textos) {
	f := fallo.De(err)
	if f == nil || f.Texto == nil {
		f = fallo.NoDisponible("ejecutor", "El ejecutor no contesta").T("error.ejecutor.no_contesta")
	}
	return &f.Mensaje, textos.Textos{"motivoNo": *f.Texto}
}

// vistaEnWifi alguna vez, hasta donde llega la historia.
func (s *Servidor) vistaEnWifi(ctx context.Context, mac string) (bool, error) {
	if v, hay := s.Series.Vistos()[mac]; hay && strings.HasPrefix(v.Donde, "AP ") {
		return true, nil
	}
	if slices.ContainsFunc(s.Vivo.Foto().Clientes(), func(c lectura.Cliente) bool { return c.MAC == mac }) {
		return true, nil
	}
	dias := 90
	x, err := s.historia(ctx, []string{mac}, &dias)
	delete(x.PorAp, lectura.APTplink) // 1.19: lo del TP-Link no es del controlador
	return err == nil && len(x.PorAp) > 0, err
}

// soloTplink: el controlador no lo ve ahora, y lo ve el TP-Link o lo último que lo vio fue el TP-Link (aunque el TP-Link lleve rato
// sin leerse).
func (s *Servidor) soloTplink(mac string) bool {
	f := s.Vivo.Foto()
	if s.c.Ahora().Sub(f.WiFiLeido) <= haceRato && slices.ContainsFunc(f.Clientes(), func(c lectura.Cliente) bool { return c.MAC == mac }) {
		return false
	}
	if f.Tplink != nil && s.c.Ahora().Sub(f.TplinkLeido) <= 2*cadaTplink && slices.ContainsFunc(f.Tplink.Clientes, func(c lectura.ClienteTplink) bool { return c.MAC == mac }) {
		return true
	}
	v, hay := s.Series.Visto(mac)
	return hay && v.Donde == lectura.ViaTplink
}

func (s *Servidor) esRed(mac string) error {
	if e := s.Inventario.Foto().DeMAC(mac); e != nil && slices.Contains(deLaRed, e.Tipo) {
		return fallo.Prohibido("de_la_red", "«%s» es parte de la red: no se bloquea", e.Nombre).T("error.bloqueo.de_la_red", "nombre", e.Nombre)
	}
	for _, a := range s.Vivo.Foto().APs() {
		if a.MACRadio == mac {
			return fallo.Prohibido("de_la_red", "«%s» es parte de la red: no se bloquea", a.Nombre).T("error.bloqueo.de_la_red", "nombre", a.Nombre)
		}
	}
	return nil
}

func motivoWifi(estado string) (*string, *textos.Texto) {
	di := func(m, t string) (*string, *textos.Texto) { x := textos.T(t); return &m, &x }
	switch estado {
	case ordenes.WifiListo:
		return nil, nil
	case ordenes.WifiNoConfigurado:
		return di("Bloquear en el Wi-Fi no está configurado en el ejecutor", "error.bloqueo.no_configurado")
	case ordenes.WifiHuella:
		return di("La huella SSH del controlador no es la guardada: no se le manda nada", "error.controlador.huella")
	case ordenes.WifiLlave:
		return di("El controlador no aceptó la llave de Tonatiuh", "error.controlador.llave")
	case ordenes.WifiRechaza:
		return di("El controlador rechazó la orden", "error.controlador.rechaza")
	case ordenes.WifiIlegible:
		return di("El controlador contestó algo que Tonatiuh no reconoce", "error.controlador.ilegible")
	}
	return di("El controlador Wi-Fi no contesta", "error.controlador.no_contesta")
}

// CambioBloqueo en la forma del contrato (también sale por el flujo en vivo).
func (s *Servidor) CambioBloqueo(c bloqueos.Cambio) (api.CambioBloqueoWifi, error) {
	return pasar[api.CambioBloqueoWifi](map[string]any{"id": c.ID, "accion": c.Accion, "mac": c.MAC, "nombre": c.Nombre, "fase": c.Fase, "paso": texto(c.Paso), "quedo": texto(c.Quedo), "sesion": texto(c.Sesion), "detalle": c.Detalle,
		"inicio": c.Inicio, "fin": c.Fin, "duraS": dura0(c.DuraS), "quien": texto(c.Quien), "textos": enAPI(c.Textos)})
}

func dura0(n int) *int {
	if n <= 0 {
		return nil
	}
	return &n
}

func (s *Servidor) BloqueosWifi(ctx context.Context, _ api.BloqueosWifiRequestObject) (api.BloqueosWifiResponseObject, error) {
	w, err := s.Bloqueos.Reciente(ctx)
	if err != nil {
		return nil, err
	}
	hechos, err := s.Bloqueos.Todos(ctx)
	if err != nil {
		return nil, err
	}
	inv := s.Inventario.Foto()
	r := api.BloqueosWifi200JSONResponse{Estado: api.BloqueosWifiEstado(w.Estado), Faltan: []api.BloqueosWifiFaltan{}, Leido: w.Leido}
	for _, f := range w.Faltan {
		r.Faltan = append(r.Faltan, api.BloqueosWifiFaltan(f))
	}
	dichos, tt := porAviso(s.avisosBloqueo())
	m, t := motivoWifi(w.Estado)
	if r.Avisos, r.Motivo = dichos, m; t != nil {
		tt["motivo"] = *t
	}
	r.Textos = enAPI(tt)
	r.PorHora.Maximo, r.PorHora.Quedan, r.PorHora.Libre = w.Maximo, w.Quedan, w.Libre
	if w.Intocables != nil {
		l := []api.IntocableWifi{}
		for _, x := range *w.Intocables {
			l = append(l, api.IntocableWifi{Mac: x.MAC, Equipo: idEquipo(inv.DeMAC(x.MAC)), Nombre: cmp.Or(inv.Nombre(x.MAC), x.Nombre, x.Porque), Porque: x.Porque})
		}
		r.Intocables = &l
	}
	if w.Excluidos != nil {
		l := []api.BloqueoWifi{}
		for _, x := range *w.Excluidos {
			b := api.BloqueoWifi{Mac: x.MAC, Nombre: texto(inv.Nombre(x.MAC)), Equipo: idEquipo(inv.DeMAC(x.MAC)), MacPrivada: lectura.MACPrivada(x.MAC), Tipo: api.BloqueoWifiTipo(x.Tipo), Marca: x.Marca, Puede: x.Tipo == ordenes.WifiAMano}
			i := slices.IndexFunc(hechos, func(c bloqueos.Cambio) bool { // la marca sola no basta: tiene que ser de esa MAC y de un bloqueo
				return c.Accion == ordenes.Bloquear && c.MAC == x.MAC && ordenes.Marca(c.ID) == x.Marca
			})
			if i >= 0 {
				b.Quien, b.Desde, b.Motivo = &hechos[i].Quien, hechos[i].Fin, texto(hechos[i].Motivo)
			}
			if !b.Puede {
				no := fallo.Conflicto("no_reconoce", "No se sabe por qué está excluida: quítala en el controlador").T("error.bloqueo.no_reconoce")
				if x.Tipo == ordenes.WifiDelControlador {
					no = fallo.Conflicto("del_controlador", "La excluyó el controlador por su cuenta: él la quita").T("error.bloqueo.del_controlador")
				}
				var tt textos.Textos
				b.MotivoNo, tt = motivoDe(no)
				b.Textos = enAPI(tt)
			}
			l = append(l, b)
		}
		r.Bloqueados = &l
	}
	for i := range hechos {
		c, err := s.CambioBloqueo(hechos[i])
		if err != nil {
			return nil, err
		}
		switch {
		case hechos[i].Fase == ordenes.EnCurso && r.EnCurso == nil:
			r.EnCurso = &c
		case hechos[i].Fase != ordenes.EnCurso && r.Ultimo == nil:
			r.Ultimo = &c
		}
	}
	return r, nil
}

func (s *Servidor) CambioBloqueoWifi(ctx context.Context, q api.CambioBloqueoWifiRequestObject) (api.CambioBloqueoWifiResponseObject, error) {
	c, err := s.Bloqueos.Uno(ctx, q.Cambio.String())
	if err != nil {
		return nil, err
	}
	r, err := s.CambioBloqueo(c)
	return api.CambioBloqueoWifi200JSONResponse(r), err
}

// puedeBloquear lo que sabe el núcleo: de quién es, si es de la red y si es el de quien pide.
func (s *Servidor) puedeBloquear(mac, ip string) (propia bool, err error) {
	if err := s.esRed(mac); err != nil {
		return true, err
	}
	l := s.deIP(ip)
	if slices.Contains(l, mac) {
		return true, fallo.Prohibido("propio", "Es el aparato desde el que lo pides: te cortarías a ti mismo").T("error.bloqueo.propio")
	}
	return len(l) > 0, nil
}

func (s *Servidor) PuedeBloquear(ctx context.Context, q api.PuedeBloquearRequestObject) (api.PuedeBloquearResponseObject, error) {
	mac := q.Mac
	if e := s.Inventario.Foto().DeMAC(mac); e == nil {
		if _, hay := s.Series.Vistos()[mac]; !hay {
			return nil, fallo.NoExiste("Eso nunca se ha visto en la red").T("error.equipo.nunca_visto")
		}
	}
	w, err := s.Bloqueos.Reciente(ctx)
	if err != nil {
		return nil, err
	}
	inv := s.Inventario.Foto()
	entra, por := s.entraPor(mac)
	r := api.PuedeBloquear200JSONResponse{Mac: mac, Nombre: texto(inv.Nombre(mac)), Equipo: idEquipo(inv.DeMAC(mac)), MacPrivada: lectura.MACPrivada(mac), EntraPor: api.PuedeBloquearEntraPor(entra), Por: texto(por)}
	propia, errN := s.puedeBloquear(mac, de(ctx).ip)
	dichos, tt := porAviso(avisosDe(mac, entra, por, propia))
	r.Avisos = dichos
	i := -1
	if w.Excluidos != nil {
		i = slices.IndexFunc(*w.Excluidos, func(x ordenes.Excluido) bool { return x.MAC == mac })
		si := i >= 0 && (*w.Excluidos)[i].Tipo != ordenes.WifiDelControlador
		if i < 0 || (*w.Excluidos)[i].Tipo != ordenes.WifiNoSeSabe {
			r.Bloqueado = &si
		}
	}
	visto, err := s.vistaEnWifi(ctx, mac)
	if err != nil {
		return nil, err
	}
	no := func() error {
		if m, t := motivoWifi(w.Estado); t != nil {
			return &fallo.Fallo{Mensaje: *m, Texto: t}
		}
		if w.Intocables == nil {
			return fallo.NoDisponible("ejecutor", "La lista de intocables no sirve (%s): no se toca nada", w.MotivoNo).T("error.bloqueo.intocables", "motivo", w.MotivoNo)
		}
		if j := slices.IndexFunc(*w.Intocables, func(x ordenes.Intocable) bool { return x.MAC == mac }); j >= 0 {
			n := cmp.Or(inv.Nombre(mac), (*w.Intocables)[j].Nombre, (*w.Intocables)[j].Porque)
			return fallo.Prohibido("intocable", "«%s» (%s) es intocable: no se bloquea", n, mac).T("error.bloqueo.intocable", "mac", mac, "nombre", n)
		}
		switch {
		case !macDeUno(mac):
			return fallo.Invalido("mac", "Esa MAC no es de un solo aparato: no se puede bloquear").T("error.bloqueo.mac")
		case errN != nil:
			return errN
		case !visto:
			return fallo.NoExiste("%s no se ha visto en el Wi-Fi", mac).T("error.bloqueo.no_visto", "mac", mac)
		case i >= 0 && (r.Bloqueado == nil || *r.Bloqueado):
			return fallo.Conflicto("ya", "%s ya está bloqueada", mac).T("error.bloqueo.ya", "mac", mac)
		case w.Quedan != nil && *w.Quedan == 0 && w.Libre != nil:
			return fallo.Demasiados("A lo más %d bloqueos por hora; el siguiente, desde %s", w.Maximo, w.Libre).T("error.bloqueo.tope", "n", w.Maximo, "libre", *w.Libre)
		}
		return nil
	}()
	if r.Puede = no == nil; no != nil {
		m, t := motivoDe(no)
		r.MotivoNo, tt["motivoNo"] = m, t["motivoNo"]
	}
	if len(tt) > 0 {
		r.Textos = enAPI(tt)
	}
	return r, nil
}

// macDeUno: ni de difusión, ni multicast, ni ceros.
func macDeUno(mac string) bool {
	n, err := strconv.ParseUint(mac[:min(2, len(mac))], 16, 8)
	return err == nil && lectura.MACValida(mac) && n&1 == 0 && mac != "00:00:00:00:00:00"
}

func motivoValido(m string) bool {
	return m != "" && utf8.ValidString(m) && utf8.RuneCountInString(m) <= maxMotivo && strings.IndexFunc(m, unicode.IsControl) < 0
}

func (s *Servidor) CambiarBloqueoWifi(ctx context.Context, q api.CambiarBloqueoWifiRequestObject) (api.CambiarBloqueoWifiResponseObject, error) {
	p, x := de(ctx), q.Body
	b := ordenes.Bloqueo{Accion: string(x.Accion), MAC: x.Mac, PIN: q.Params.XPin, Origen: p.ip, Confirmado: o(x.Confirmado, false)}
	motivo := strings.TrimSpace(o(x.Motivo, ""))
	c, err := func() (bloqueos.Cambio, error) {
		// 1.19: lo primero, haya o no bloqueos en la Pi: el controlador no lo ve y bloquearlo ahí no lo saca del TP-Link
		if b.Accion == ordenes.Bloquear && s.soloTplink(b.MAC) {
			return bloqueos.Cambio{}, fallo.Conflicto("mac", "Solo se puede bloquear lo que ve el controlador Cisco; ese aparato está en el TP-Link").T("error.bloqueo.solo_cisco")
		}
		// si no está puesto, no se mira nada más ni se gasta el PIN
		w, err := s.Bloqueos.Ver(ctx, false)
		if err != nil {
			return bloqueos.Cambio{}, err
		}
		if w.Estado == ordenes.WifiNoConfigurado {
			return bloqueos.Cambio{}, fallo.NoDisponible("ejecutor", "Bloquear en el Wi-Fi no está configurado en el ejecutor").T("error.bloqueo.no_configurado").Con(map[string]any{"motivo": "no_configurado"})
		}
		if b.Accion == ordenes.Bloquear && !motivoValido(motivo) || motivo != "" && !motivoValido(motivo) {
			return bloqueos.Cambio{}, fallo.Invalido("motivo", "Motivo: de 1 a %d caracteres, sin caracteres de control", maxMotivo).T("error.bloqueo.motivo", "n", maxMotivo)
		}
		if !macDeUno(b.MAC) {
			return bloqueos.Cambio{}, fallo.Invalido("mac", "Esa MAC no es de un solo aparato: no se puede bloquear").T("error.bloqueo.mac")
		}
		nombre := texto(s.Inventario.Foto().Nombre(b.MAC))
		if o(nombre, "") != o(x.Nombre, "") {
			return bloqueos.Cambio{}, fallo.Conflicto("nombre", "Su nombre ya no es ese: vuelve a mirar a quién es").T("error.bloqueo.nombre").Con(map[string]any{"actual": nombre})
		}
		var avisos []avisoBloqueo
		if b.Accion == ordenes.Bloquear {
			propia, err := s.puedeBloquear(b.MAC, p.ip)
			if err != nil {
				return bloqueos.Cambio{}, err
			}
			if visto, err := s.vistaEnWifi(ctx, b.MAC); err != nil || !visto {
				return bloqueos.Cambio{}, errors.Join(err, fallo.NoExiste("%s no se ha visto en el Wi-Fi", b.MAC).T("error.bloqueo.no_visto", "mac", b.MAC))
			}
			entra, por := s.entraPor(b.MAC)
			avisos = avisosDe(b.MAC, entra, por, propia)
		}
		c, err := s.Bloqueos.Cambiar(ctx, b, nombre, motivo, p.ses.Usuario)
		if f := fallo.De(err); f != nil && f.HTTP == 428 {
			dichos, tt := porAviso(avisos)
			err = f.Con(map[string]any{"nombre": nombre, "mac": b.MAC, "avisos": dichos, "textos": enAPI(tt)})
		}
		return c, err
	}()
	if err != nil {
		if f := fallo.De(err); f != nil && f.Detalle["motivo"] != "no_configurado" && f.Detalle["cambio"] == nil { // todo intento queda en la bitácora
			err = errors.Join(err, s.Acciones.AnotarRechazo(ctx, err, p.ses.Usuario, p.ip, "wifi: "+b.Accion, b.MAC))
		}
		return nil, err
	}
	r, err := s.CambioBloqueo(c)
	return api.CambiarBloqueoWifi202JSONResponse(r), err
}
