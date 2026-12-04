package servidor

import (
	"cmp"
	"context"
	"slices"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/sesiones"
	"tonatiuh/backend/internal/textos"
	"tonatiuh/backend/internal/wifi"
)

const desconexionMin = 10 * 60 // s: menos que esto es un iPhone que durmió su Wi-Fi, no una desconexión

// FichaWifi (1.17): como el «Client Details» del 9800. La pared, lo mínimo: sin IP, VLAN, autenticación ni historia.
func (s *Servidor) FichaWifi(ctx context.Context, q api.FichaWifiRequestObject) (api.FichaWifiResponseObject, error) {
	mac := lectura.MAC(q.Mac)
	pared := de(ctx).ses.Rol == sesiones.Pared
	f, inv, ahora := s.Vivo.Foto(), s.Inventario.Foto(), s.c.Ahora()
	r := api.FichaWifi{Mac: mac, Equipo: idEquipo(inv.DeMAC(mac)), Nombre: texto(inv.Nombre(mac)), Conexion: api.FichaWifiConexionNinguna}
	visto := r.Equipo != nil
	if c, hay := clienteDe(f.Clientes(), mac); hay && ahora.Sub(f.WiFiLeido) <= haceRato {
		r.Conexion, r.Ahora, visto = api.FichaWifiConexionWifi, s.estadoWifi(ctx, c, ahora, pared), true
	}
	if f.Tplink != nil && ahora.Sub(f.TplinkLeido) <= 2*cadaTplink {
		for _, c := range f.Tplink.Clientes {
			if c.MAC == mac {
				r.Tplink, visto = clienteTplinkFicha(c, f.TplinkLeido, pared), true
				if r.Conexion == api.FichaWifiConexionNinguna {
					r.Conexion, r.Ahora = api.FichaWifiConexionTplink, estadoTplink(c, f.TplinkLeido, pared)
				}
			}
		}
	}
	if r.Conexion == api.FichaWifiConexionNinguna {
		for _, p := range f.Puertos() {
			for _, m := range p.MACs {
				if m.MAC == mac && p.Vecino == nil {
					visto, r.Conexion = true, api.FichaWifiConexionCable
					if s.dondeCrudo(mac, "switch "+p.Puerto, ahora.Unix()) == viaTplink { // detrás del TP-Link del estudio: nunca «cable»
						r.Conexion = api.FichaWifiConexionTplink
					}
				}
			}
		}
	}
	r.Bloqueable = r.Conexion == api.FichaWifiConexionWifi // 1.19: solo lo del controlador se bloquea
	if !pared {
		h, err := s.historiaWifi(ctx, mac, ahora, int64(o(q.Params.Horas, 24))*3600, r.Conexion != api.FichaWifiConexionNinguna)
		if err != nil {
			return nil, err
		}
		r.Historia, visto = h, visto || len(h.Senal) > 0
	}
	if _, hay := s.Series.Vistos()[mac]; !visto && !hay {
		return nil, fallo.NoExiste("No se ha visto esa MAC").T("error.wifi.no_visto")
	}
	return api.FichaWifi200JSONResponse(r), nil
}

func clienteDe(l []lectura.Cliente, mac string) (lectura.Cliente, bool) {
	for _, c := range l {
		if c.MAC == mac {
			return c, true
		}
	}
	return lectura.Cliente{}, false
}

// estadoWifi: lo de la última lectura del controlador, con la calidad y desde cuándo está conectado sin cortes.
func (s *Servidor) estadoWifi(ctx context.Context, c lectura.Cliente, ahora time.Time, pared bool) *api.EstadoWifi {
	e := &api.EstadoWifi{Ap: c.AP, Ssid: texto(c.SSID), Canal: medido(c.Canal), Snr: medido(c.SNR), Mbps: mbps(c.Mbps), Flujos: c.Flujos}
	if b := api.EstadoWifiBanda(c.BandaSabida()); b != "" {
		e.Banda = &b
	}
	if c.Protocolo != "" {
		p := api.ProtocoloWifi(c.Protocolo)
		e.Protocolo = &p
	}
	if !pared {
		e.Ip, e.Vlan, e.Autenticacion = texto(c.IP), c.VLAN, texto(c.Autenticacion)
	}
	porRssi, porSnr := "", ""
	if c.ConSenal() {
		e.Rssi, porRssi = &c.RSSI, calidad(c.RSSI)
	}
	if c.SNR > 0 {
		porSnr = wifi.CalidadSNR(float64(c.SNR))
	}
	q := func(x string) *string {
		if x == "" {
			return nil
		}
		return &x
	}
	e.Calidad.Nivel, e.Calidad.PorRssi, e.Calidad.PorSnr = (*api.CalidadWifiNivel)(q(wifi.Peor(porRssi, porSnr))), (*api.CalidadWifiPorRssi)(q(porRssi)), (*api.CalidadWifiPorSnr)(q(porSnr))
	if tr, err := s.Series.DeCliente(ctx, c.MAC, ahora.Add(-30*24*time.Hour).Unix(), ahora.Unix()+1); err == nil && len(tr) > 0 {
		d := tr[len(tr)-1].Desde
		for i := len(tr) - 1; i > 0 && tr[i].Desde-tr[i-1].Hasta <= desconexionMin; i-- { // sin cortes: cambiar de AP no es desconectarse
			d = tr[i-1].Desde
		}
		e.ConectadoDesde = fechaP(&d)
	} else if c.Desde != nil {
		e.ConectadoDesde = c.Desde
	}
	return e
}

// estadoTplink (1.19): «ahora» de uno que solo ve el TP-Link, de lo que él dice; sin señal, canal ni calidad. Nulo si va por cable.
func estadoTplink(c lectura.ClienteTplink, leido time.Time, pared bool) *api.EstadoWifi {
	x, es := c.Cliente(leido)
	if !es {
		return nil
	}
	r := &api.EstadoWifi{Ap: x.AP, Ssid: texto(x.SSID), Mbps: c.Mbps, ConectadoDesde: x.Desde}
	if b := api.EstadoWifiBanda(x.Banda); b != "" {
		r.Banda = &b
	}
	if !pared {
		r.Ip = texto(x.IP)
	}
	return r
}

// clienteTplinkFicha: lo que dice el TP-Link; su firmware no da la señal.
func clienteTplinkFicha(c lectura.ClienteTplink, leido time.Time, pared bool) *api.ClienteTplink {
	r := &api.ClienteTplink{Nombre: texto(c.Nombre), Cableado: c.Cableado, Invitado: c.Invitado, Leido: leido.UTC(), Nota: texto("El TP-Link no da la señal"),
		Textos: enAPI(textos.Textos{"nota": textos.T("tplink.sin_senal")})}
	if !pared {
		r.Ip = texto(c.IP)
	}
	if b := api.ClienteTplinkBanda(c.Banda); b != "" {
		r.Banda = &b
	}
	if c.BajadaBps != nil {
		n := int(*c.BajadaBps)
		r.BajadaBps = &n
	}
	if c.SubidaBps != nil {
		n := int(*c.SubidaBps)
		r.SubidaBps = &n
	}
	return r
}

// historiaWifi en [ahora-rango, ahora]: cambios de AP, desconexiones (no se vio con el controlador midiendo), huecos y la señal. También
// la desconexión que ya venía de antes del rango (si se había visto antes: uno nuevo no estaba desconectado) y la que sigue abierta
// (no está ahora con el controlador), que termina en ahora.
func (s *Servidor) historiaWifi(ctx context.Context, mac string, ahora time.Time, rango int64, conectado bool) (*api.HistoriaWifi, error) {
	fin := ahora.Unix() + 1
	ini := fin - rango
	tr, err := s.Series.DeCliente(ctx, mac, ini, fin)
	if err != nil {
		return nil, err
	}
	antes, err := s.Series.DeCliente(ctx, mac, ini-series.DiasCrudo*series.Dia, ini)
	if err != nil {
		return nil, err
	}
	// 1.19: los huecos de su fuente: los del controlador si anduvo por él (o no se sabe), los del TP-Link si anduvo por el TP-Link
	todos := append(slices.Clone(antes), tr...)
	delTplink := slices.ContainsFunc(todos, func(t series.TramoWiFi) bool { return t.AP == lectura.APTplink })
	var huecos [][2]int64
	if !delTplink || slices.ContainsFunc(todos, func(t series.TramoWiFi) bool { return t.AP != lectura.APTplink }) {
		if huecos, err = s.Series.Huecos(ctx, ini, fin, desconexionMin, "ap.*"); err != nil {
			return nil, err
		}
	}
	if delTplink {
		h, err := s.Series.Huecos(ctx, ini, fin, desconexionMin, "tplink.*")
		if err != nil {
			return nil, err
		}
		huecos = unirHuecos(append(huecos, h...))
	}
	h := map[string]any{"desde": fecha(ini), "hasta": ahora.UTC(), "cambiosAp": []any{}, "desconexiones": []any{}, "huecos": []any{}, "senal": []any{}}
	for _, x := range huecos {
		h["huecos"] = append(h["huecos"].([]any), map[string]any{"desde": fecha(x[0]), "hasta": fecha(x[1])})
	}
	medido := func(a, z int64) (r [][2]int64) { // el corte, sin lo que el controlador no midió
		for _, x := range huecos {
			if x[1] <= a || x[0] >= z {
				continue
			}
			if x[0] > a {
				r = append(r, [2]int64{a, x[0]})
			}
			a = max(a, x[1])
		}
		if a < z {
			r = append(r, [2]int64{a, z})
		}
		return r
	}
	// el mínimo es el ritmo de la fuente: 10 min con el controlador; el del TP-Link si de un lado o del otro estaba en él (1.20)
	minimo := func(aps ...string) int64 {
		if slices.Contains(aps, lectura.APTplink) {
			return series.HuecoTplink
		}
		return desconexionMin
	}
	desconexiones := func(a, z, min int64) {
		for _, x := range medido(a, z) {
			if x[1]-x[0] >= min {
				hasta := fecha(x[1])
				if x[1] >= fin {
					hasta = ahora.UTC()
				}
				h["desconexiones"] = append(h["desconexiones"].([]any), map[string]any{"desde": fecha(x[0]), "hasta": hasta})
			}
		}
	}
	if len(antes) > 0 && (len(tr) > 0 || !conectado) { // venía desconectado de antes del rango
		z := fin
		if len(tr) > 0 {
			z = tr[0].Desde
		}
		ap := antes[len(antes)-1].AP
		if len(tr) > 0 {
			ap = cmp.Or(tr[0].AP, ap)
		}
		desconexiones(max(ini, antes[len(antes)-1].Hasta+series.CadaLectura), z, minimo(antes[len(antes)-1].AP, ap))
	}
	for i, t := range tr {
		p := map[string]any{"desde": fecha(t.Desde), "hasta": fecha(t.Hasta), "ap": t.AP, "rssi": nil, "snr": nil}
		if t.SNR > 0 {
			p["snr"] = t.SNR
		}
		if t.ConSenal() {
			p["rssi"] = t.RSSI
		}
		h["senal"] = append(h["senal"].([]any), p)
		if i == 0 {
			continue
		}
		a := tr[i-1]
		if a.AP != t.AP {
			h["cambiosAp"] = append(h["cambiosAp"].([]any), map[string]any{"cuando": fecha(t.Desde), "de": a.AP, "a": t.AP})
		}
		desconexiones(a.Hasta+series.CadaLectura, t.Desde, minimo(a.AP, t.AP))
	}
	if len(tr) > 0 && !conectado { // se fue y no ha vuelto
		desconexiones(tr[len(tr)-1].Hasta+series.CadaLectura, fin, minimo(tr[len(tr)-1].AP))
	}
	r, err := pasar[api.HistoriaWifi](h)
	return &r, err
}

// unirHuecos: ordenados y sin encimarse.
func unirHuecos(h [][2]int64) [][2]int64 {
	slices.SortFunc(h, func(a, b [2]int64) int { return cmp.Compare(a[0], b[0]) })
	var r [][2]int64
	for _, x := range h {
		if n := len(r); n > 0 && x[0] <= r[n-1][1] {
			r[n-1][1] = max(r[n-1][1], x[1])
			continue
		}
		r = append(r, x)
	}
	return r
}
