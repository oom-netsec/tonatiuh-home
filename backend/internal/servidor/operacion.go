package servidor

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/bloqueos"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/informes"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/respaldos"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/sesiones"
	"tonatiuh/backend/internal/syslogred"
	"tonatiuh/backend/internal/tareas"
	"tonatiuh/backend/internal/textos"
	"tonatiuh/backend/internal/wifi"
)

func (s *Servidor) Salud(ctx context.Context, _ api.SaludRequestObject) (api.SaludResponseObject, error) {
	l, err := s.hallazgos(ctx)
	if err != nil {
		return nil, err
	}
	r := api.Salud200JSONResponse{}
	for _, h := range l {
		r = append(r, api.Hallazgo{Nivel: api.HallazgoNivel(h.Nivel), Regla: h.Regla, Objeto: h.Objeto, Equipo: uidP(h.Equipo), Puerto: h.Puerto, Nombre: s.nombre(h.Objeto, h.Equipo), Que: h.Que, Revisar: h.Revisar, Textos: enAPI(h.Textos)})
	}
	return r, nil
}

func (s *Servidor) Incidentes(ctx context.Context, q api.IncidentesRequestObject) (api.IncidentesResponseObject, error) {
	l, err := s.incidentes(ctx, o(q.Params.Dias, 7))
	return api.Incidentes200JSONResponse(l), err
}

func (s *Servidor) Foto(ctx context.Context, q api.FotoRequestObject) (api.FotoResponseObject, error) {
	t, err := time.Parse(time.RFC3339, q.Params.Cuando)
	ahora := s.c.Ahora()
	if err != nil || t.After(ahora.Add(time.Minute)) || !series.HayDatosCrudos(t.Unix(), ahora) {
		return nil, fallo.Invalido("cuando", "Un momento de los últimos %d días", series.DiasCrudo).T("error.operacion.cuando", "n", series.DiasCrudo)
	}
	c, cuando, p, err := s.informe().Foto(ctx, t.Unix(), s.Vivo.Foto().Puertos())
	if err != nil {
		return nil, err
	}
	inv := s.Inventario.Foto()
	l := make([]lectura.Cliente, len(c))
	for i, x := range c {
		l[i] = x.Cliente
	}
	_, an := wifi.Mapa(inv, l, func(c lectura.Cliente) float64 { return float64(c.RSSI) })
	var cw *time.Time
	if cuando > 0 {
		cw = fechaP(&cuando)
	}
	pu := []map[string]any{}
	for _, x := range p {
		pu = append(pu, map[string]any{"puerto": x.Puerto, "descripcion": x.Descripcion, "estado": x.Estado, "mbps": x.Mbps, "entradaBps": x.Entrada, "salidaBps": x.Salida})
	}
	return pasar[api.Foto200JSONResponse](map[string]any{"cuando": t.UTC(), "cuandoWifi": cw, "clientes": paraPared(ctx, s.clientes(l)), "puertos": pu, "anillos": anillos(inv, an)})
}

func (s *Servidor) Estadisticas(ctx context.Context, q api.EstadisticasRequestObject) (api.EstadisticasResponseObject, error) {
	dias := o(q.Params.Dias, 7)
	l, err := recordar(&s.memo, "estadisticas "+strconv.Itoa(dias), time.Minute, func() ([]informes.Dia, error) { return s.informe().Estadisticas(context.WithoutCancel(ctx), dias) })
	if err != nil {
		return nil, err
	}
	r := []map[string]any{}
	for _, d := range l {
		top := []map[string]any{}
		for _, t := range d.Top {
			top = append(top, map[string]any{"puerto": t.Puerto, "bytes": t.Bytes})
		}
		r = append(r, map[string]any{"fecha": d.Fecha, "maxClientes": d.MaxClientes, "horaMax": d.HoraMax, "nuevos": d.Nuevos, "saltos": d.Saltos, "caidasPuertos": d.CaidasPuertos, "topPuertos": top, "presenciaMin": d.PresenciaMin})
	}
	return pasar[api.Estadisticas200JSONResponse](r)
}

func (s *Servidor) ClavesMetricas(context.Context, api.ClavesMetricasRequestObject) (api.ClavesMetricasResponseObject, error) {
	return api.ClavesMetricas200JSONResponse(s.Series.Claves()), nil
}

func flot(v float64) *float32 { x := float32(math.Round(v*100) / 100); return &x }

// serie de una clave: cruda hasta 24 h; por hora para más.
func (s *Servidor) serie(ctx context.Context, clave string, horas int) (api.Serie, error) {
	unidad, hay := series.Unidad(clave)
	if !hay {
		return api.Serie{}, fallo.NoExiste("Esa métrica no existe").T("error.operacion.metrica")
	}
	fin := s.c.Ahora().Unix() + 1
	ini := fin - int64(horas)*3600
	r := api.Serie{Clave: clave, Unidad: unidad, PorHora: horas > 24, Puntos: []api.Punto{}}
	if p, sentido, es := series.PuertoDeTasa(clave); es {
		desde := ini
		if sentido == "descartes" {
			desde -= ventanaDescartes
		}
		l, err := s.Series.Puerto(ctx, p, desde, fin)
		if err != nil {
			return r, err
		}
		switch sentido {
		case "entrada":
			return tasas(r, l, func(m series.MuestraPuerto) float64 { return float64(m.EntradaBps) }, fin), nil
		case "salida":
			return tasas(r, l, func(m series.MuestraPuerto) float64 { return float64(m.SalidaBps) }, fin), nil
		}
		return descartes(r, l, ini, fin), nil
	}
	if mac, es := series.ClienteDeSenal(clave); es {
		w, err := s.Series.DeCliente(ctx, mac, ini, fin)
		l := []series.Tramo{}
		for _, t := range w {
			if t.ConSenal() {
				l = append(l, t.Valor(float64(t.RSSI)))
			}
		}
		if r.PorHora {
			return porHora(r, l, ini, fin), err
		}
		return tramos(r, l, ini, fin), err
	}
	if r.PorHora {
		l, err := s.Series.MetricaHoras(ctx, clave, ini, fin)
		if err != nil {
			return r, err
		}
		c, err := s.Series.Metrica(ctx, clave, desdeCrudas(l, ini, fin), fin) // las horas que aún no se resumen: de las crudas
		return horasGuardadas(r, l, c, ini, fin), err
	}
	l, err := s.Series.Metrica(ctx, clave, ini, fin)
	return tramos(r, l, ini, fin), err
}

// vacio: un punto sin valor, que corta la línea (1.21: lo no medido se ve como hueco, también al final del rango).
func vacio(ts int64) api.Punto { return api.Punto{T: fecha(ts)} }

// desdeCrudas: desde dónde las horas no tienen resumen guardado (resumirHoras solo guarda horas completas): la siguiente a la última
// guardada, y a lo más la hora anterior a la que corre.
func desdeCrudas(l []series.Hora, ini, fin int64) int64 {
	d := ini
	if n := len(l); n > 0 {
		d = l[n-1].TS + 3600
	}
	return max(d, (fin-1)/3600*3600-3600)
}

// horasGuardadas (MetricaHoras): una hora sin resumen es hueco. Las que aún no se resumen (la que corre) salen de las crudas, como en
// porHora; el hueco final solo si de verdad no se midió.
func horasGuardadas(r api.Serie, l []series.Hora, crudas []series.Tramo, ini, fin int64) api.Serie {
	for i, h := range l {
		if i > 0 && h.TS-l[i-1].TS > 3600 {
			r.Puntos = append(r.Puntos, vacio(l[i-1].TS+3600))
		}
		r.Puntos = append(r.Puntos, api.Punto{T: fecha(h.TS), V: flot(h.Prom), Min: flot(h.Min), Max: flot(h.Max)})
	}
	if len(l) == 0 && len(crudas) == 0 {
		return r
	}
	if n := len(l); n > 0 && len(crudas) > 0 && crudas[0].Desde >= l[n-1].TS+2*3600 { // un apagón que «resumir» aún no vio: hueco, no línea
		r.Puntos = append(r.Puntos, vacio(l[n-1].TS+3600))
	}
	return porHora(r, crudas, desdeCrudas(l, ini, fin), fin)
}

// tramos: uno son dos puntos; un hueco se ve como hueco, no como línea, también el del final del rango.
func tramos(r api.Serie, l []series.Tramo, ini, fin int64) api.Serie {
	for i, t := range l {
		if i > 0 && t.Desde-l[i-1].Hasta > 3*series.CadaLectura {
			r.Puntos = append(r.Puntos, api.Punto{T: fecha(l[i-1].Hasta + series.CadaLectura)})
		}
		r.Puntos = append(r.Puntos, api.Punto{T: fecha(max(t.Desde, ini)), V: flot(t.V)})
		if t.Hasta > max(t.Desde, ini) {
			r.Puntos = append(r.Puntos, api.Punto{T: fecha(t.Hasta), V: flot(t.V)})
		}
	}
	if n := len(l); n > 0 && fin-l[n-1].Hasta > 3*series.CadaLectura {
		r.Puntos = append(r.Puntos, vacio(l[n-1].Hasta+series.CadaLectura))
	}
	return r
}

// porHora resume tramos que no tienen resumen guardado.
func porHora(r api.Serie, l []series.Tramo, ini, fin int64) api.Serie {
	for h, i := ini/3600*3600, 0; h < fin; h += 3600 {
		for i < len(l) && l[i].Hasta+series.CadaLectura <= h {
			i++
		}
		var suma, seg float64
		mn, mx := math.Inf(1), math.Inf(-1)
		for _, t := range l[i:] {
			if t.Desde >= h+3600 {
				break
			}
			if p := float64(t.Peso(h, h+3600)); p > 0 {
				suma, seg, mn, mx = suma+t.V*p, seg+p, min(mn, t.V), max(mx, t.V)
			}
		}
		if seg > 0 {
			r.Puntos = append(r.Puntos, api.Punto{T: fecha(h), V: flot(suma / seg), Min: flot(mn), Max: flot(mx)})
		} else if n := len(r.Puntos); n > 0 && r.Puntos[n-1].V != nil { // una hora sin medir: hueco (uno basta para cortar)
			r.Puntos = append(r.Puntos, vacio(h))
		}
	}
	return r
}

// tasas de un puerto; lo no medido (en medio y al final del rango) es hueco.
func tasas(r api.Serie, l []series.MuestraPuerto, valor func(series.MuestraPuerto) float64, fin int64) api.Serie {
	if !r.PorHora {
		for i, m := range l {
			if i > 0 && m.TS-l[i-1].TS > 3*series.CadaLectura {
				r.Puntos = append(r.Puntos, vacio(l[i-1].TS+series.CadaLectura))
			}
			r.Puntos = append(r.Puntos, api.Punto{T: fecha(m.TS), V: flot(valor(m))})
		}
		if n := len(l); n > 0 && fin-l[n-1].TS > 3*series.CadaLectura {
			r.Puntos = append(r.Puntos, vacio(l[n-1].TS+series.CadaLectura))
		}
		return r
	}
	var antes int64 = -1
	for i := 0; i < len(l); {
		h := l[i].TS / 3600
		if antes >= 0 && h-antes > 1 {
			r.Puntos = append(r.Puntos, vacio((antes+1)*3600))
		}
		antes = h
		var suma, seg float64
		mn, mx := math.Inf(1), 0.0
		for ; i < len(l) && l[i].TS/3600 == h; i++ {
			v := valor(l[i])
			suma, seg, mn, mx = suma+v*float64(l[i].Segundos), seg+float64(l[i].Segundos), min(mn, v), max(mx, v)
		}
		r.Puntos = append(r.Puntos, api.Punto{T: fecha(h * 3600), V: flot(suma / seg), Min: flot(mn), Max: flot(mx)})
	}
	if n := len(l); n > 0 && fin-l[n-1].TS > 3*series.CadaLectura && (antes+1)*3600 < fin { // la hora recién empezada no es hueco si la última muestra es reciente
		r.Puntos = append(r.Puntos, vacio((antes+1)*3600))
	}
	return r
}

const ventanaDescartes = 900 // s: la misma de hoy (derivative de 15 min en HA)

// descartes por hora: los de los últimos 15 min, llevados a una hora. Lo anterior a ini solo llena la primera ventana.
func descartes(r api.Serie, l []series.MuestraPuerto, ini, fin int64) api.Serie {
	var d, seg int64
	j, porMomento := 0, map[int64]float64{}
	for _, m := range l {
		for d, seg = d+m.Descartes, seg+m.Segundos; l[j].TS <= m.TS-ventanaDescartes; j++ {
			d, seg = d-l[j].Descartes, seg-l[j].Segundos
		}
		porMomento[m.TS] = float64(d) * 3600 / float64(max(seg, 1))
	}
	l = l[sort.Search(len(l), func(i int) bool { return l[i].TS >= ini }):]
	return tasas(r, l, func(m series.MuestraPuerto) float64 { return porMomento[m.TS] }, fin)
}

func (s *Servidor) Metrica(ctx context.Context, q api.MetricaRequestObject) (api.MetricaResponseObject, error) {
	r, err := s.serie(ctx, q.Clave, o(q.Params.Horas, 24))
	return api.Metrica200JSONResponse(r), err
}

func (s *Servidor) Internet(ctx context.Context, _ api.InternetRequestObject) (api.InternetResponseObject, error) {
	if s.Vivo.Foto().Internet == nil {
		return nil, sinDatos("del internet", "error.sin_datos.internet")
	}
	r, err := s.InternetAhora(ctx)
	return api.Internet200JSONResponse(r), err
}

func (s *Servidor) Proveedor(ctx context.Context, _ api.ProveedorRequestObject) (api.ProveedorResponseObject, error) {
	type dos struct{ dias, meses []informes.Periodo }
	x, err := recordar(&s.memo, "proveedor", time.Minute, func() (d dos, err error) {
		d.dias, d.meses, err = s.informe().Proveedor(context.WithoutCancel(ctx))
		return
	})
	if err != nil {
		return nil, err
	}
	pone := func(l []informes.Periodo) []api.ProveedorPeriodo {
		r := []api.ProveedorPeriodo{}
		for _, p := range l {
			r = append(r, api.ProveedorPeriodo{Periodo: p.Nombre, Minutos: p.Minutos, SinInternet: p.SinInternet, PorProveedor: p.PorProveedor, EnCasa: p.EnCasa, Disponibilidad: float32(p.Disponibilidad),
				LatenciaMs: f32(p.Latencia), BajadaMbps: f32(p.Bajada), SubidaMbps: f32(p.Subida)})
		}
		return r
	}
	return api.Proveedor200JSONResponse{Dias: pone(x.dias), Meses: pone(x.meses)}, nil
}

func (s *Servidor) Energia(ctx context.Context, _ api.EnergiaRequestObject) (api.EnergiaResponseObject, error) {
	t, horas, l, hs, err := s.informe().Energia(ctx, s.Vivo.Foto().Puertos())
	if err != nil {
		return nil, err
	}
	huecos := []map[string]any{}
	for _, h := range hs {
		huecos = append(huecos, map[string]any{"desde": fecha(h[0]), "hasta": fecha(h[1])})
	}
	p := []map[string]any{}
	for _, x := range l {
		p = append(p, map[string]any{"puerto": x.Puerto, "descripcion": x.Descripcion, "watts": x.Watts, "kwhMes": x.KWhMes})
	}
	return pasar[api.Energia200JSONResponse](map[string]any{"watts": t.Watts, "kwhMes": t.KWhMes, "horas": horas, "huecos": huecos, "puertos": p})
}

func (s *Servidor) SaludPi(ctx context.Context, _ api.SaludPiRequestObject) (api.SaludPiResponseObject, error) {
	d := s.Vivo.Foto().Pi
	if d == nil {
		return nil, sinDatos("de la Pi", "error.sin_datos.pi")
	}
	x := *d
	if x.VoltajeConocido && !x.BajoVoltajeArr { // el kernel solo dice el de ahora: «desde el arranque» es lo que se ha medido
		ahora := s.c.Ahora().Unix()
		l, err := s.Series.Metrica(ctx, "pi.bajo_voltaje", max(ahora-int64(x.EncendidoH*3600), ahora-series.DiasCrudo*series.Dia), ahora+1)
		if err != nil {
			return nil, err
		}
		x.BajoVoltajeArr = x.BajoVoltaje || slices.ContainsFunc(l, func(t series.Tramo) bool { return t.V > 0 })
	}
	return pasar[api.SaludPi200JSONResponse](x)
}

const diasSyslog = 14 // por vuelta; el cursor sigue hacia atrás hasta los 6 meses

func (s *Servidor) Syslog(ctx context.Context, q api.SyslogRequestObject) (api.SyslogResponseObject, error) {
	p := syslogred.Pedido{Emisor: o(q.Params.Emisor, ""), SevMaxima: o(q.Params.Severidad, 6), Limite: o(q.Params.Limite, 100), Dias: diasSyslog}
	if c := o(q.Params.Cursor, ""); c != "" {
		ns, n, _ := strings.Cut(c, "-")
		t, err := strconv.ParseInt(ns, 10, 64)
		k, err2 := strconv.Atoi(n)
		if err != nil || err2 != nil || k < 0 || k > 10_000 {
			return nil, fallo.Invalido("cursor", "Cursor inválido").T("error.peticion.cursor")
		}
		p.Antes, p.Salta = time.Unix(0, t), k
	}
	l, sigue, err := syslogred.Recientes(ctx, s.c.Syslog, s.c.Ahora().In(s.c.Zona), p)
	if err != nil {
		return nil, err
	}
	r := api.Syslog200JSONResponse{Datos: []api.Syslog{}}
	for _, m := range l {
		t := m.Texto
		if t == "" {
			t = m.Crudo
		}
		r.Datos = append(r.Datos, api.Syslog{Cuando: m.Cuando().UTC(), Emisor: m.Equipo, Severidad: m.Severidad, Codigo: texto(m.Cisco), Texto: t})
	}
	if len(l) == p.Limite {
		u, k := l[len(l)-1].Cuando(), 0
		for _, m := range l {
			if m.Cuando().Equal(u) {
				k++
			}
		}
		if u.Equal(p.Antes) {
			k += p.Salta
		}
		c := fmt.Sprintf("%d-%d", u.UnixNano(), k)
		r.Siguiente = &c
	} else if !sigue.IsZero() {
		c := fmt.Sprintf("%d-0", sigue.UnixNano())
		r.Siguiente = &c
	}
	return r, nil
}

func (s *Servidor) ConfigCambios(ctx context.Context, _ api.ConfigCambiosRequestObject) (api.ConfigCambiosResponseObject, error) {
	m, err := s.mensajes(ctx, 30, informes.PatronConfig)
	r := api.ConfigCambios200JSONResponse{}
	for _, c := range informes.CambiosConfig(m) {
		x := api.CambioConfig{Cuando: c.Cuando, Emisor: c.Emisor, Quien: c.Quien, Texto: c.Texto}
		if c.Desde != nil && ipv4(*c.Desde) {
			x.Desde = c.Desde
		}
		r = append(r, x)
	}
	return r, err
}

func ipv4(t string) bool {
	p := strings.Split(t, ".")
	if len(p) != 4 {
		return false
	}
	for _, x := range p {
		if n, err := strconv.Atoi(x); err != nil || n < 0 || n > 255 {
			return false
		}
	}
	return true
}

// ── bitácora ────────────────────────────────────────────────────────────────

func asiento(a bitacora.Asiento) (api.Asiento, error) {
	t, err := time.Parse(time.RFC3339Nano, a.Cuando)
	return api.Asiento{N: int(a.N), Cuando: t, Quien: a.Quien, Desde: a.Desde, Que: a.Que, Objeto: a.Objeto, Antes: a.Antes, Despues: a.Despues, Ok: a.OK, Detalle: a.Detalle, Hash: a.Hash}, err
}

func (s *Servidor) Bitacora(ctx context.Context, q api.BitacoraRequestObject) (api.BitacoraResponseObject, error) {
	n, err := cursor(q.Params.Cursor)
	if err != nil {
		return nil, err
	}
	limite := o(q.Params.Limite, 100)
	l, err := s.Libro.Pagina(ctx, n, limite+1)
	if err != nil {
		return nil, err
	}
	r := api.Bitacora200JSONResponse{Datos: []api.Asiento{}}
	for i, a := range l {
		if i == limite {
			c := strconv.FormatInt(l[i-1].N, 10)
			r.Siguiente = &c
			break
		}
		rol := de(ctx).ses.Rol
		a.Antes, a.Despues = sinReservaJSON(a.Que, a.Antes, rol), sinReservaJSON(a.Que, a.Despues, rol)
		if rol != sesiones.Admin && strings.HasPrefix(a.Que, "wifi: ") {
			a.Detalle, _, _ = strings.Cut(a.Detalle, bloqueos.SoloAdmin)
		}
		x, err := asiento(a)
		if err != nil {
			return nil, err
		}
		r.Datos = append(r.Datos, x)
	}
	return r, nil
}

func (s *Servidor) VerificarBitacora(ctx context.Context, _ api.VerificarBitacoraRequestObject) (api.VerificarBitacoraResponseObject, error) {
	v, err := recordar(&s.memo, "bitacora", time.Minute, func() (bitacora.Verificacion, error) { return s.Libro.Verificar(context.WithoutCancel(ctx)) })
	if err != nil {
		return nil, err
	}
	return api.VerificarBitacora200JSONResponse{Integra: v.Integra, Renglones: int(v.Renglones), PrimeraFalla: ent(v.PrimeraFalla), Verificada: v.Verificada}, nil
}

type exporta struct {
	s   *Servidor
	ctx context.Context
}

func (e exporta) VisitExportarBitacoraResponse(w http.ResponseWriter) error {
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Content-Disposition", `attachment; filename="bitacora.ndjson"`)
	return e.s.Libro.Exportar(e.ctx, w)
}

func (s *Servidor) ExportarBitacora(ctx context.Context, _ api.ExportarBitacoraRequestObject) (api.ExportarBitacoraResponseObject, error) {
	p := de(ctx)
	return exporta{s, ctx}, s.Libro.Asentar(ctx, bitacora.Asiento{Quien: p.ses.Usuario, Desde: p.ip, Que: "exportar bitácora", OK: true})
}

// ── respaldos ───────────────────────────────────────────────────────────────

func respaldo(r respaldos.Respaldo) api.Respaldo {
	return api.Respaldo{Id: r.ID, Tipo: api.RespaldoTipo(r.Tipo), Bytes: r.Bytes, Tomado: r.Tomado, Origen: api.RespaldoOrigen(r.Origen)}
}

func (s *Servidor) ListarRespaldos(ctx context.Context, _ api.ListarRespaldosRequestObject) (api.ListarRespaldosResponseObject, error) {
	l, err := s.Respaldos.Lista(ctx)
	r := api.ListarRespaldos200JSONResponse{}
	for _, e := range l {
		x := api.RespaldosEquipo{Equipo: e.ID, Nombre: e.Nombre, Automatico: e.Automatico, Arranque: e.Arranque, EnVivo: e.EnVivo, EnVivoNo: texto(e.EnVivoNo), Textos: enAPI(e.Textos), Respaldos: []api.Respaldo{}}
		for _, y := range e.Respaldos {
			x.Respaldos = append(x.Respaldos, respaldo(y))
		}
		r = append(r, x)
	}
	return r, err
}

const topeRespaldo = 90 * time.Second

func (s *Servidor) TomarRespaldo(ctx context.Context, q api.TomarRespaldoRequestObject) (api.TomarRespaldoResponseObject, error) {
	p := de(ctx)
	ctx, fin := context.WithTimeout(context.WithoutCancel(ctx), topeRespaldo) // cerrar la app no lo deja a medias
	defer fin()
	x, nuevo, err := s.Respaldos.Tomar(ctx, q.Equipo, "boton", p.ses.Usuario, p.ip)
	return api.TomarRespaldo200JSONResponse{Respaldo: respaldo(x), Nuevo: nuevo}, err
}

func (s *Servidor) SubirRespaldo(ctx context.Context, q api.SubirRespaldoRequestObject) (api.SubirRespaldoResponseObject, error) {
	p := de(ctx)
	d, err := base64.StdEncoding.DecodeString(q.Body.Base64)
	if err != nil {
		return nil, fallo.Invalido("archivo", "Archivo inválido").T("error.respaldo.archivo")
	}
	x, err := s.Respaldos.Subir(ctx, q.Equipo, d, p.ses.Usuario, p.ip)
	return api.SubirRespaldo200JSONResponse(respaldo(x)), err
}

func (s *Servidor) VerRespaldo(ctx context.Context, q api.VerRespaldoRequestObject) (api.VerRespaldoResponseObject, error) {
	t, err := s.Respaldos.Ver(ctx, q.Equipo, q.Respaldo)
	return api.VerRespaldo200JSONResponse{Texto: t}, err
}

func comparacion(c respaldos.Comparacion) api.Comparacion {
	r := api.Comparacion{A: c.A, B: c.B, Filas: make([]api.FilaDif, 0, len(c.Filas))}
	r.Cuenta.Cambia, r.Cuenta.Quita, r.Cuenta.Agrega = c.Cambia, c.Quita, c.Agrega
	for _, f := range c.Filas {
		r.Filas = append(r.Filas, api.FilaDif{T: api.FilaDifT(f.T), A: f.A, B: f.B, Na: f.NA, Nb: f.NB})
	}
	return r
}

// soloGuardados: «ahora» y «arranque» le piden una copia al switch (escribe por SNMP y abre TFTP): solo admin.
func soloGuardados(ctx context.Context, lados ...string) error {
	if de(ctx).ses.Rol != sesiones.Admin && (slices.Contains(lados, "ahora") || slices.Contains(lados, "arranque")) {
		return fallo.Prohibido("sin_permiso", "Pedirle la configuración al equipo es solo del administrador; compara respaldos guardados").T("error.respaldo.solo_admin")
	}
	return nil
}

func (s *Servidor) CompararRespaldos(ctx context.Context, q api.CompararRespaldosRequestObject) (api.CompararRespaldosResponseObject, error) {
	if err := soloGuardados(ctx, q.Params.A, q.Params.B); err != nil {
		return nil, err
	}
	c, err := s.Respaldos.Comparar(ctx, q.Equipo, q.Params.A, q.Params.B, de(ctx).ses.Usuario)
	return api.CompararRespaldos200JSONResponse(comparacion(c)), err
}

func (s *Servidor) CompararPuertos(ctx context.Context, q api.CompararPuertosRequestObject) (api.CompararPuertosResponseObject, error) {
	if err := soloGuardados(ctx, q.Params.Respaldo); err != nil {
		return nil, err
	}
	c, err := s.Respaldos.CompararPuertos(ctx, q.Equipo, q.Params.Respaldo, q.Params.A, q.Params.B, de(ctx).ses.Usuario)
	return api.CompararPuertos200JSONResponse(comparacion(c)), err
}

func (s *Servidor) BorrarRespaldo(ctx context.Context, q api.BorrarRespaldoRequestObject) (api.BorrarRespaldoResponseObject, error) {
	p := de(ctx)
	return api.BorrarRespaldo204Response{}, s.Respaldos.Borrar(ctx, q.Equipo, q.Respaldo, p.ses.Usuario, p.ip)
}

type archivo struct {
	nombre string
	d      []byte
}

func (a archivo) VisitDescargarRespaldoResponse(w http.ResponseWriter) error {
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, a.nombre))
	return api.DescargarRespaldo200ApplicationoctetStreamResponse{Body: io.NopCloser(bytes.NewReader(a.d)), ContentLength: int64(len(a.d))}.VisitDescargarRespaldoResponse(w)
}

func (s *Servidor) DescargarRespaldo(ctx context.Context, q api.DescargarRespaldoRequestObject) (api.DescargarRespaldoResponseObject, error) {
	p := de(ctx)
	d, n, err := s.Respaldos.Descargar(ctx, q.Equipo, q.Respaldo, p.ses.Usuario, p.ip)
	return archivo{n, d}, err
}

// ── acciones ────────────────────────────────────────────────────────────────

// Accion en la forma del contrato (también sale por el flujo en vivo).
func (s *Servidor) Accion(e ordenes.Estado) api.AccionEstado {
	var dura *int
	if e.DuraS > 0 {
		dura = &e.DuraS
	}
	var sw *string
	if e.Switch != "" {
		sw = &e.Switch
	}
	return api.AccionEstado{Switch: sw, Programada: uidP(texto(e.Programada)), DuraS: dura, Paso: paso[api.AccionEstadoPaso](e.Paso), Quien: texto(e.Quien), Id: uid(e.ID), Accion: api.AccionEstadoAccion(e.Accion), Puerto: e.Puerto, Fase: api.AccionEstadoFase(e.Fase), Antes: e.Antes, Despues: e.Despues, Detalle: e.Detalle, Inicio: e.Inicio, Fin: e.Fin, Textos: enAPI(e.Textos)}
}

// AccionPared: la pared sabe qué corre y cómo acabó, no lo que se escribió en un puerto.
func (s *Servidor) AccionPared(e ordenes.Estado) api.AccionEstado {
	e.Programada = ""
	if e.Accion == "descripcion" || e.Accion == "vlan" {
		e.Antes, e.Despues, e.Detalle, e.Textos = nil, nil, "", nil
	}
	return s.Accion(e)
}

func paso[T ~string](p string) *T {
	if p == "" {
		return nil
	}
	x := T(p)
	return &x
}

// Tarea en la forma del contrato (también sale por el flujo en vivo).
func (s *Servidor) Tarea(t tareas.Tarea) api.Tarea {
	return api.Tarea{Id: uid(t.ID), Tarea: api.TareaTarea(t.Clase), Equipo: t.Equipo, Nombre: t.Nombre, Fase: api.TareaFase(t.Fase), Antes: t.Antes, Despues: t.Despues, Detalle: t.Detalle,
		Inicio: t.Inicio, Fin: t.Fin, DuraS: &t.DuraS, Paso: paso[api.TareaPaso](t.Paso), Quien: texto(t.Quien), Textos: enAPI(t.Textos)}
}

func (s *Servidor) AccionesDisponibles(_ context.Context, q api.AccionesDisponiblesRequestObject) (api.AccionesDisponiblesResponseObject, error) {
	clave, err := s.claveSwitch(q.Params.Switch)
	if err != nil {
		return nil, err
	}
	if !s.escribe(clave) { // solo se lee: cada puerto, sin acciones y con por qué
		r := api.AccionesDisponibles200JSONResponse{}
		d, _ := s.Vivo.Foto().DeSwitch(clave)
		if d == nil {
			return nil, sinDatos("del switch", "error.sin_datos.switch")
		}
		for _, p := range d.Puertos {
			t := textos.T("accion.motivo_no.sin_escritura")
			r = append(r, api.AccionDisponible{Puerto: texto(p.Puerto), Acciones: []api.AccionDisponibleAcciones{}, MotivoNo: texto("Este switch solo se lee: el ejecutor no lo tiene configurado para escribir"),
				Textos: enAPI(textos.Textos{"motivoNo": t})})
		}
		return r, nil
	}
	d, err := s.Acciones.DisponiblesDe(clave)
	if err != nil {
		return nil, err
	}
	r, err := pasar[api.AccionesDisponibles200JSONResponse](d)
	prot := s.Acciones.ProtegidosDe(clave)
	for i := range r {
		t := textos.Textos{}
		switch {
		case r[i].MotivoNo != nil && *r[i].MotivoNo == ordenes.SinProtegidos:
			t["motivoNo"] = textos.T("accion.motivo_no.sin_protegidos")
		case r[i].MotivoNo != nil && *r[i].MotivoNo == ordenes.SinCDP:
			t["motivoNo"] = textos.T("accion.motivo_no.sin_cdp")
		case r[i].MotivoNo != nil:
			t["motivoNo"] = textos.T("accion.sin_pin")
		}
		if r[i].Puerto != nil && r[i].Aviso != nil && prot[*r[i].Puerto].Enlace != "" {
			t["aviso"] = textos.T("accion.protegido.enlace_switch", "nombre", prot[*r[i].Puerto].Enlace)
		}
		if r[i].NoProgramable != nil && r[i].Puerto != nil {
			t["noProgramable"] = textos.T("error.programada.puerto", "puerto", *r[i].Puerto)
		}
		r[i].Textos = enAPI(t)
	}
	return r, err
}

func (s *Servidor) EjecutarAccion(ctx context.Context, q api.EjecutarAccionRequestObject) (api.EjecutarAccionResponseObject, error) {
	clave, err := s.escribible(q.Body.Switch)
	if err != nil {
		return nil, err
	}
	if clave == principal {
		clave = ""
	}
	p := de(ctx)
	e, err := s.Acciones.Ejecutar(ctx, ordenes.Accion{Switch: clave, Accion: string(q.Body.Accion), Puerto: q.Body.Puerto, Valor: q.Body.Valor, PIN: q.Params.XPin, Origen: p.ip, Confirmado: o(q.Body.Confirmado, false)}, p.ses.Usuario)
	return api.EjecutarAccion202JSONResponse(s.Accion(e)), err
}

func (s *Servidor) AccionEstado(ctx context.Context, q api.AccionEstadoRequestObject) (api.AccionEstadoResponseObject, error) {
	e, err := s.Acciones.Estado(ctx, q.Accion)
	if de(ctx).ses.Rol == sesiones.Pared {
		return api.AccionEstado200JSONResponse(s.AccionPared(e)), err
	}
	return api.AccionEstado200JSONResponse(s.Accion(e)), err
}
