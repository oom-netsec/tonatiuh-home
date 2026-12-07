package servidor

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/informes"
	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/sesiones"
	"tonatiuh/backend/internal/syslogred"
	"tonatiuh/backend/internal/textos"
	"tonatiuh/backend/internal/vivo"
)

func (s *Servidor) presentes() []api.Presencia {
	f := s.Vivo.Foto()
	r := []api.Presencia{}
	for _, p := range s.informe().Presencia(f.Clientes(), f.Puertos()) {
		r = append(r, api.Presencia{Equipo: uid(p.Equipo.ID), Nombre: p.Equipo.Nombre, EnCasa: p.EnCasa, Piso: p.Piso, Donde: p.Donde, Vista: fechaP(p.Vista), Textos: enAPI(p.Textos)})
	}
	return r
}

func (s *Servidor) Presencia(context.Context, api.PresenciaRequestObject) (api.PresenciaResponseObject, error) {
	return api.Presencia200JSONResponse(s.presentes()), nil
}

func (s *Servidor) PresenciaLinea(ctx context.Context, q api.PresenciaLineaRequestObject) (api.PresenciaLineaResponseObject, error) {
	e, err := s.hallar(q.Equipo)
	if err != nil {
		return nil, err
	}
	l, err := s.informe().LineaPresencia(ctx, e, o(q.Params.Horas, 24))
	if err != nil {
		return nil, err
	}
	r := api.PresenciaLinea200JSONResponse{}
	for _, f := range l {
		r = append(r, struct {
			Desde  time.Time `json:"desde"`
			EnCasa bool      `json:"enCasa"`
			Hasta  time.Time `json:"hasta"`
			Piso   *string   `json:"piso"`
		}{fecha(f.Desde), f.EnCasa, fecha(f.Hasta), f.Piso})
	}
	return r, nil
}

func (s *Servidor) CasaPisos(context.Context, api.CasaPisosRequestObject) (api.CasaPisosResponseObject, error) {
	l := []map[string]any{}
	for _, p := range s.Inventario.Foto().Pisos {
		l = append(l, pisoAPI(p))
	}
	return pasar[api.CasaPisos200JSONResponse](l)
}

// pisoAPI: un piso en la forma del contrato (0.2: con sus medidas y su fondo).
func pisoAPI(p inventario.Piso) map[string]any {
	c := []map[string]any{}
	for _, q := range p.Cuartos {
		m := map[string]any{"nombre": q.Nombre, "x": q.X, "y": q.Y, "ancho": q.Ancho, "fondo": q.Fondo}
		if len(q.Puntos) > 2 {
			m["puntos"] = q.Puntos
		}
		c = append(c, m)
	}
	muros := p.Muros
	if muros == nil {
		muros = [][]float64{}
	}
	return map[string]any{"id": p.ID, "titulo": p.Titulo, "alturaCm": p.AlturaCm, "muros": muros, "cuartos": c, "anchoCm": p.AnchoCm, "fondoCm": p.FondoCm, "fondo": p.Fondo}
}

// Internet en la forma del contrato (también sale por el flujo en vivo).
func (s *Servidor) InternetAhora(ctx context.Context) (api.Internet, error) {
	f := s.Vivo.Foto()
	var r api.Internet
	if i := f.Internet; i != nil {
		r.EnLinea, r.Modem, r.LatenciaMs, r.PerdidaPct = &i.EnLinea, &i.Modem, f32(i.LatenciaMs), f32(i.PerdidaPct)
	}
	if v := f.Velocidad; v != nil {
		r.BajadaMbps, r.SubidaMbps, r.VelocidadMedida = f32(&v.BajadaMbps), f32(&v.SubidaMbps), noCero(f.VelocidadEn)
	}
	if c := f.Consumo; c != nil {
		r.ConsumoBajadaBps, r.ConsumoSubidaBps = f32(&c.BajadaBps), f32(&c.SubidaBps)
	}
	ahora := s.c.Ahora().Unix()
	l, err := s.Series.Caidas(ctx, ahora-30*series.Dia)
	if err != nil {
		return r, err
	}
	if c := s.Vivo.CaidaEnCurso(); c != nil {
		if len(l) > 0 && l[0].Inicio == c.Inicio { // ya está guardada, y sigue
			l = l[1:]
		}
		l = append([]series.Caida{*c}, l...)
	}
	for _, c := range l {
		r.Caidas30d++
		if c.Inicio >= ahora-7*series.Dia {
			r.Caidas7d++
		}
	}
	caido := float32(0)
	for _, c := range l { // de la que empezó antes de los 7 días solo cuenta lo de dentro
		caido += float32(max(0, c.Fin-max(c.Inicio, ahora-7*series.Dia))) / 60
	}
	r.CaidoMin7d = &caido
	if len(l) > 0 {
		r.UltimaCaida = &struct {
			Inicio  time.Time `json:"inicio"`
			Minutos float32   `json:"minutos"`
		}{fecha(l[0].Inicio), float32(l[0].Fin-l[0].Inicio) / 60}
	}
	return r, nil
}

func (s *Servidor) hallazgos(ctx context.Context) ([]informes.Hallazgo, error) {
	return recordar(&s.memo, "salud", 30*time.Second, func() ([]informes.Hallazgo, error) {
		ctx := context.WithoutCancel(ctx)
		m, err := s.mensajes(ctx, 30, informes.PatronDominio)
		if err != nil {
			return nil, err
		}
		f := s.Vivo.Foto()
		l, err := s.informe().Salud(ctx, f.Puertos(), f.APs(), f.Clientes(), m)
		var propios []informes.Hallazgo
		if s.Propios != nil {
			propios = s.Propios()
		}
		if _, err := s.Acciones.Disponibles(); err != nil {
			if f := fallo.De(err); f != nil && f.Detalle["motivo"] == "protegidos" {
				h := informes.Hallazgo{Nivel: "problema", Regla: "protegidos", Objeto: "Puertos protegidos", Que: f.Mensaje, Revisar: "Corregir protegidos.json en el servidor; mientras, no se puede cambiar nada",
					Textos: textos.Textos{"objeto": textos.T("hallazgo.objeto.protegidos"), "revisar": textos.T("hallazgo.protegidos.revisar")}}
				if f.Texto != nil {
					h.Textos = h.Textos.Con("que", textos.T("hallazgo.protegidos.que", "motivo", *f.Texto))
				}
				propios = append(propios, h)
			}
		}
		if y := f.Syslog; y != nil && y.ConfigTopado > s.c.Ahora().Unix()-series.Dia { //
			propios = append(propios, informes.Hallazgo{Nivel: "revisar", Regla: "config_topado", Objeto: "Syslog", Que: fmt.Sprintf("Llegaron más de %d «CONFIG_I» por minuto de un emisor: se descartaron los de más", syslogred.PorMinutoConfig),
				Revisar: "Alguien en la red manda mensajes con la IP del switch o del EWC; los cambios de ese minuto pueden faltar en la línea de tiempo",
				Textos:  textos.Textos{"que": textos.T("hallazgo.config_topado.que", "n", syslogred.PorMinutoConfig), "revisar": textos.T("hallazgo.config_topado.revisar")}})
		}
		for _, x := range s.Vivo.Fuentes() { // El TP-Link bloqueó la entrada (2 h)
			if x.ID == lectura.Tplink && x.Error != nil && *x.Error == lectura.TplinkBloqueado {
				propios = append(propios, informes.Hallazgo{Nivel: "problema", Regla: "tplink_bloqueado", Objeto: "TP-Link", Que: "El TP-Link bloqueó la entrada por demasiados intentos",
					Revisar: "TPLINK_USUARIO y TPLINK_CONTRASENA en el servidor; el bloqueo dura 2 h y Tonatiuh no reintenta mientras",
					Textos:  textos.Textos{"que": textos.T("hallazgo.tplink_bloqueado.que"), "revisar": textos.T("hallazgo.tplink_bloqueado.revisar")}})
			}
			if x.ID == lectura.Tplink && x.Error != nil && *x.Error == lectura.TplinkContrasena { //: no reintenta solo
				propios = append(propios, informes.Hallazgo{Nivel: "problema", Regla: "tplink_contrasena", Objeto: "TP-Link", Que: "El TP-Link no aceptó el usuario o la contraseña",
					Revisar: "TPLINK_USUARIO y TPLINK_CONTRASENA en el servidor; Tonatiuh no vuelve a intentar hasta que cambien, para no bloquear al dueño fuera de su TP-Link",
					Textos:  textos.Textos{"que": textos.T("hallazgo.tplink_contrasena.que"), "revisar": textos.T("hallazgo.tplink_contrasena.revisar")}})
			}
			if x.ID == lectura.Tplink && x.Error != nil && *x.Error == lectura.TplinkRechazo { // Un 403 al entrar
				propios = append(propios, informes.Hallazgo{Nivel: "problema", Regla: "tplink_rechazo", Objeto: "TP-Link", Que: "El TP-Link rechazó la entrada (la contraseña o el protocolo)",
					Revisar: "TPLINK_USUARIO y TPLINK_CONTRASENA en el servidor; si están bien, el aparato pide otro protocolo y hay que reportarlo. Tonatiuh no vuelve a intentar hasta que cambien los secretos",
					Textos:  textos.Textos{"que": textos.T("hallazgo.tplink_rechazo.que"), "revisar": textos.T("hallazgo.tplink_rechazo.revisar")}})
			}
		}
		propios = append(propios, s.cercaDelTope(ctx)...)
		propios = append(propios, s.direccionesRaras()...)
		no, errNo := s.hallazgosProgramadas(ctx)
		propios, err = append(propios, no...), errors.Join(err, errNo)
		l = append(propios, l...)
		return l, err
	})
}

func (s *Servidor) incidentes(ctx context.Context, dias int) ([]api.Incidente, error) {
	return recordar(&s.memo, "incidentes "+strconv.Itoa(dias), 30*time.Second, func() ([]api.Incidente, error) {
		ctx := context.WithoutCancel(ctx)
		m, err := s.mensajes(ctx, dias, informes.PatronesIncidentes...)
		if err != nil {
			return nil, err
		}
		a, err := s.Acciones.Hechas(ctx, s.c.Ahora().Unix()-int64(dias)*series.Dia)
		if err != nil {
			return nil, err
		}
		l, err := s.informe().Incidentes(ctx, dias, s.Vivo.Foto().Puertos(), m, a)
		if err != nil {
			return nil, err
		}
		r := []api.Incidente{}
		for _, i := range l {
			x := api.Incidente{Id: fecha(i.Inicio).Format(time.RFC3339) + "-" + i.Causa, Inicio: fecha(i.Inicio), Fin: fechaP(i.Fin), Causa: api.IncidenteCausa(i.Causa), Titulo: i.Titulo, Porque: i.Porque, Textos: enAPI(i.Textos)}
			x.Linea = make([]struct {
				Cuando time.Time                `json:"cuando"`
				Fuente api.IncidenteLineaFuente `json:"fuente"`
				Texto  string                   `json:"texto"`
				Textos *api.Textos              `json:"textos,omitempty"`
			}, 0, len(i.Linea))
			for _, y := range i.Linea {
				x.Linea = append(x.Linea, struct {
					Cuando time.Time                `json:"cuando"`
					Fuente api.IncidenteLineaFuente `json:"fuente"`
					Texto  string                   `json:"texto"`
					Textos *api.Textos              `json:"textos,omitempty"`
				}{fecha(y.TS), api.IncidenteLineaFuente(y.Fuente), y.Texto, enAPI(y.Textos)})
			}
			r = append(r, x)
		}
		return r, nil
	})
}

// Resumen de la portada (también sale por el flujo en vivo).
func (s *Servidor) Resumen(ctx context.Context) (api.Resumen, error) {
	r := api.Resumen{Estado: "ok", Presencia: s.presentes(), Clientes: len(s.Vivo.Foto().Clientes())}
	var err error
	if e := s.Acciones.Actual(); e != nil {
		x := s.Accion(*e)
		r.Accion = &x
	}
	if p := s.Acciones.PlanActual(); p != nil {
		x, err := s.Plan(*p)
		if err != nil {
			return r, err
		}
		r.Plan = &x
	}
	l := []api.Tarea{}
	for _, t := range s.Tareas.Actuales() {
		l = append(l, s.Tarea(t))
	}
	r.Tareas = &l
	if r.Internet, err = s.InternetAhora(ctx); err != nil {
		return r, err
	}
	h, err := s.hallazgos(ctx)
	if err != nil {
		return r, err
	}
	for _, x := range h { // «por revisar» son hallazgos; «problemas», equipos (la lista de la portada)
		if x.Nivel != "info" {
			r.PorRevisar++
		}
	}
	cambiadas := s.macCambiadas()
	for _, v := range s.porAprobar() {
		if cambiadas[v.MAC] != nil { // se sabe quién parece: lo dice Salud
			continue
		}
		if s.c.Ahora().Unix()-v.Ultima <= series.Dia {
			r.DesconocidosHoy++
		}
	}
	r.Equipos = []struct {
		Estado api.ResumenEquiposEstado `json:"estado"`
		Id     openapi_types.UUID       `json:"id"`
	}{}
	if p := s.Vivo.Foto().SondaPuerta; p != nil && !p.OK && s.fuenteFresca(lectura.Sondas) { // 0.2: sin equipos que vigilar, la puerta de enlace
		r.Problemas++
		r.Estado = "caido"
	}
	for _, e := range s.Inventario.Foto().Vigentes() {
		estado, _ := s.Vivo.Estado(e.ID)
		r.Equipos = append(r.Equipos, struct {
			Estado api.ResumenEquiposEstado `json:"estado"`
			Id     openapi_types.UUID       `json:"id"`
		}{api.ResumenEquiposEstado(estado), uid(e.ID)})
		if e.Etapa != inventario.EnUso || estado != "caido" && estado != "aviso" {
			continue
		}
		r.Problemas++
		if r.Estado != "caido" {
			r.Estado = api.ResumenEstado(estado)
		}
	}
	r.Trafico = []struct {
		Enlace     openapi_types.UUID `json:"enlace"`
		EntradaBps float32            `json:"entradaBps"`
		SalidaBps  float32            `json:"salidaBps"`
	}{}
	for _, e := range s.enlaces() {
		if e.entrada != nil && e.salida != nil {
			r.Trafico = append(r.Trafico, struct {
				Enlace     openapi_types.UUID `json:"enlace"`
				EntradaBps float32            `json:"entradaBps"`
				SalidaBps  float32            `json:"salidaBps"`
			}{uid(e.ID), float32(*e.entrada), float32(*e.salida)})
		}
	}
	i, err := s.incidentes(ctx, 7)
	if err == nil && len(i) > 0 {
		r.UltimaCaida = &i[0]
	}
	return r, err
}

func (s *Servidor) CasaResumen(ctx context.Context, _ api.CasaResumenRequestObject) (api.CasaResumenResponseObject, error) {
	r, err := s.Resumen(ctx)
	if de(ctx).ses.Rol == sesiones.Pared {
		r = ResumenPared(r)
	}
	return api.CasaResumen200JSONResponse(r), err
}

// ResumenPared es el mismo, sin lo que se escribe en un puerto.
func ResumenPared(r api.Resumen) api.Resumen {
	if r.Plan != nil {
		p := PlanPared(*r.Plan)
		r.Plan = &p
	}
	return r
}

// ── cámaras ─────────────────────────────────────────────────────────────────

func (s *Servidor) ListarCamaras(context.Context, api.ListarCamarasRequestObject) (api.ListarCamarasResponseObject, error) {
	r, f := api.ListarCamaras200JSONResponse{}, s.Vivo.Foto()
	for _, e := range s.Inventario.Foto().Vigentes() {
		for _, x := range e.Flujos {
			c := api.Camara{Id: vivo.Flujo(e, x), Equipo: uid(e.ID), Canal: o(x.Canal, 1), Nombre: e.Nombre, Lugar: lugar(e.Lugar), Estado: "desconocido"}
			if x.Canal != nil {
				c.Nombre += " " + strconv.Itoa(*x.Canal)
			}
			if d, hay := f.Camaras[vivo.Flujo(e, x)]; hay {
				c.Codec, c.Estado = texto(d.Codec), "caido"
				if d.OK {
					c.Estado = "ok"
				}
			}
			r = append(r, c)
		}
	}
	return r, nil
}

// FlujoCamara: {camara} es el id que da listarCamaras. El permiso dura 2 minutos y solo sirve a esta sesión; las rutas ya lo llevan.
func (s *Servidor) FlujoCamara(ctx context.Context, q api.FlujoCamaraRequestObject) (api.FlujoCamaraResponseObject, error) {
	for _, e := range s.Inventario.Foto().Vigentes() {
		for _, x := range e.Flujos {
			n := vivo.Flujo(e, x)
			if n != q.Camara {
				continue
			}
			if _, hay := s.Vivo.Foto().Camaras[n]; !hay {
				return nil, fallo.NoDisponible("recolector", "El video de esa cámara todavía no está listo").T("error.camara.no_lista")
			}
			vence := s.c.Ahora().Add(dura)
			k := s.firmaVideo(n, de(ctx).ses.ID, vence.Unix())
			v := "?" + url.Values{"src": {n}, "clave": {k}}.Encode()
			return api.FlujoCamara200JSONResponse{Webrtc: "/video/ws" + v, Mse: "/video/mse" + v, Clave: k, Expira: vence.UTC()}, nil
		}
	}
	return nil, fallo.NoExiste("Esa cámara no existe").T("error.camara.no_existe")
}

// fuenteFresca: ya leyó y no está caída (una vieja no dice cómo están las cosas ahora).
func (s *Servidor) fuenteFresca(id string) bool {
	for _, f := range s.Vivo.Fuentes() {
		if f.ID == id {
			return f.Estado != "caido"
		}
	}
	return false
}
