package servidor

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"tonatiuh/backend/internal/agenda"
	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/informes"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/programadas"
	"tonatiuh/backend/internal/textos"
)

const enSalud = 7 * 24 * time.Hour // lo que un programado que no se hizo se queda en Salud

func corrida(c programadas.Corrida) api.CorridaProgramada {
	return api.CorridaProgramada{Tocaba: c.Tocaba, Cuando: c.Cuando, Resultado: api.CorridaProgramadaResultado(c.Resultado), Accion: uidP(c.Accion), Motivo: c.Motivo, Textos: enAPI(c.Textos)}
}

// programable: por qué hoy no se podría, y el aviso del puerto. d: lo que dice el ejecutor.
func programable(d []ordenes.Disponible, errD error, accion, puerto string) (aviso *string, no *string, t *textos.Texto) {
	decir := func(m string, x textos.Texto) (*string, *string, *textos.Texto) { return aviso, &m, &x }
	if errD != nil {
		if f := fallo.De(errD); f != nil && f.Texto != nil {
			return decir(f.Mensaje, *f.Texto)
		}
		return decir("El ejecutor no contesta", textos.T("error.ejecutor.no_contesta"))
	}
	i := slices.IndexFunc(d, func(x ordenes.Disponible) bool { return x.Puerto != nil && *x.Puerto == puerto })
	if i < 0 {
		return decir("Puerto inexistente", textos.T("error.accion.puerto_inexistente"))
	}
	aviso = d[i].Aviso
	l := slices.IndexFunc(d[i].Limitadas, func(x ordenes.Limitada) bool { return x.Accion == accion && x.Estado == "rechazada" })
	switch {
	case d[i].MotivoNo != nil:
		return decir(*d[i].MotivoNo, textos.T("accion.sin_pin"))
	case slices.Contains(d[i].Programables, accion):
		return aviso, nil, nil
	case len(d[i].Programables) == 0:
	case l >= 0:
		return decir(d[i].Limitadas[l].Motivo, d[i].Limitadas[l].Textos["motivo"])
	case strings.HasPrefix(accion, "poe_") && !slices.Contains(d[i].Programables, "poe_reiniciar"):
		return decir(puerto+" no tiene PoE", textos.T("error.accion.sin_poe", "puerto", puerto))
	case accion == "vlan" && aviso == nil:
		return decir(puerto+" es troncal: su VLAN de acceso no aplica", textos.T("error.accion.troncal", "puerto", puerto))
	}
	return decir("En "+puerto+" no se programa nada: está protegido", textos.T("error.programada.puerto", "puerto", puerto))
}

// Programada en la forma del contrato (también sale por el flujo en vivo).
func (s *Servidor) Programada(p programadas.Programada) (api.Programada, error) {
	d, err := s.Acciones.DisponiblesDe(cmp.Or(p.Switch, principal))
	return s.programada(p, d, err)
}

func (s *Servidor) programada(p programadas.Programada, d []ordenes.Disponible, errD error) (r api.Programada, err error) {
	if r.Cuando, err = pasar[api.Cuando](p.Cuando); err != nil {
		return r, err
	}
	r.Id, r.Accion, r.Puerto, r.Valor, r.Zona, r.Quien, r.Creada, r.Activa = uid(p.ID), api.ProgramadaAccion(p.Accion), p.Puerto, p.Valor, p.Zona, p.Quien, p.Creada, p.Activa
	r.Siguiente = p.Siguiente(s.c.Ahora(), s.c.Zona)
	if p.Switch != "" {
		r.Switch = &p.Switch
	}
	if p.PorConfirmar {
		r.PorConfirmar, r.Aviso = &p.PorConfirmar, p.Aviso
	}
	if c := p.Cancelada; c != nil {
		r.Cancelada = &struct {
			Cuando time.Time `json:"cuando"`
			Quien  string    `json:"quien"`
		}{c.Cuando, c.Quien}
	}
	if len(p.Corridas) > 0 {
		c := corrida(p.Corridas[0])
		r.Ultima = &c
	}
	if p.Activa {
		_, no, t := programable(d, errD, p.Accion, p.Puerto)
		if no == nil || t.Clave == "accion.sin_pin" { // lo que no se arregla solo, primero
			if dicho, x := s.Agenda.SinPermiso(p.ID); x != nil {
				no, t = &dicho, x
			}
		}
		if r.MotivoNo = no; t != nil {
			r.Textos = enAPI(textos.Textos{"motivoNo": *t})
		}
	}
	return r, nil
}

func (s *Servidor) Programadas(ctx context.Context, _ api.ProgramadasRequestObject) (api.ProgramadasResponseObject, error) {
	l, err := s.Agenda.Lista(ctx)
	if err != nil {
		return nil, err
	}
	r := api.Programadas200JSONResponse{Datos: []api.Programada{}, Zona: s.c.Zona.String(), Maximo: programadas.Maximo}
	for _, p := range l {
		d, errD := s.Acciones.DisponiblesDe(cmp.Or(p.Switch, principal)) // las de cada switch, con lo suyo
		x, err := s.programada(p, d, errD)
		if err != nil {
			return nil, err
		}
		r.Datos = append(r.Datos, x)
	}
	return r, nil
}

func (s *Servidor) Programar(ctx context.Context, q api.ProgramarRequestObject) (api.ProgramarResponseObject, error) {
	clave, err := s.escribible(q.Body.Switch)
	if err != nil {
		return nil, err
	}
	if clave == principal {
		clave = ""
	}
	c, err := pasar[agenda.Cuando](q.Body.Cuando)
	if err != nil {
		return nil, err
	}
	p := de(ctx)
	x, err := s.Agenda.Crear(ctx, programadas.Programada{Switch: clave, Accion: string(q.Body.Accion), Puerto: q.Body.Puerto, Valor: q.Body.Valor, Cuando: c, Quien: p.ses.Usuario, Cuenta: p.ses.Cuenta(), Desde: p.ip}, q.Params.XPin, o(q.Body.Confirmado, false))
	if err != nil {
		return nil, err
	}
	r, err := s.Programada(x)
	return api.Programar201JSONResponse(r), err
}

func (s *Servidor) SimularProgramada(_ context.Context, q api.SimularProgramadaRequestObject) (api.SimularProgramadaResponseObject, error) {
	clave, err := s.claveSwitch(q.Params.Switch)
	if err != nil {
		return nil, err
	}
	c := agenda.Cuando{Tipo: string(q.Params.Tipo), Fecha: o(q.Params.Fecha, ""), Hora: q.Params.Hora}
	if q.Params.Dias != nil {
		c.Dias = strings.Split(*q.Params.Dias, ",")
	}
	if !c.Valido() {
		return nil, fallo.Invalido("cuando", "Falta la fecha o los días").T("error.programada.cuando")
	}
	ahora := s.c.Ahora()
	r := api.SimularProgramada200JSONResponse{Siguientes: []time.Time{}}
	for t, hay := c.Siguiente(ahora, s.c.Zona); hay && len(r.Siguientes) < 5; t, hay = c.Siguiente(t, s.c.Zona) {
		r.Siguientes = append(r.Siguientes, t.UTC())
	}
	if len(r.Siguientes) == 0 {
		return nil, fallo.Invalido("cuando", "Esa hora ya pasó").T("error.programada.pasada")
	}
	if r.Siguientes[0].Sub(ahora) > agenda.MaxDias*24*time.Hour {
		return nil, fallo.Invalido("cuando", "A lo más con %d días de anticipación", agenda.MaxDias).T("error.programada.lejos", "n", agenda.MaxDias)
	}
	d, errD := s.Acciones.DisponiblesDe(clave) // las de ese switch (B19)
	if errD == nil && !slices.ContainsFunc(d, func(x ordenes.Disponible) bool { return x.Puerto != nil && *x.Puerto == q.Params.Puerto }) {
		return nil, fallo.NoExiste("Puerto inexistente").T("error.accion.puerto_inexistente")
	}
	aviso, no, t := programable(d, errD, string(q.Params.Accion), q.Params.Puerto)
	if r.Aviso, r.MotivoNo = aviso, no; t != nil {
		r.Textos = enAPI(textos.Textos{"motivoNo": *t})
	}
	return r, nil
}

func (s *Servidor) CancelarProgramada(ctx context.Context, q api.CancelarProgramadaRequestObject) (api.CancelarProgramadaResponseObject, error) {
	p := de(ctx)
	return api.CancelarProgramada204Response{}, s.Agenda.Cancelar(ctx, q.Programada, p.ses.Usuario, p.ip)
}

func (s *Servidor) CorridasProgramada(ctx context.Context, q api.CorridasProgramadaRequestObject) (api.CorridasProgramadaResponseObject, error) {
	p, err := s.Agenda.Una(ctx, q.Programada)
	if err != nil {
		return nil, err
	}
	n, err := cursor(q.Params.Cursor) // la última que se enseñó
	if err != nil {
		return nil, err
	}
	limite := o(q.Params.Limite, 50)
	r, ultima := api.CorridasProgramada200JSONResponse{Datos: []api.CorridaProgramada{}}, 0
	for _, c := range p.Corridas {
		if n > 0 && int64(c.N) >= n {
			continue
		}
		if len(r.Datos) == limite {
			x := fmt.Sprint(ultima)
			r.Siguiente = &x
			break
		}
		r.Datos = append(r.Datos, corrida(c))
		ultima = c.N
	}
	return r, nil
}

// hallazgosProgramadas para Salud: lo último que no se hizo.
func (s *Servidor) hallazgosProgramadas(ctx context.Context) (l []informes.Hallazgo, err error) {
	ps, err := s.Agenda.Lista(ctx)
	for _, p := range ps {
		if len(p.Corridas) == 0 || p.Corridas[0].Resultado != programadas.NoSeHizo || s.c.Ahora().Sub(p.Corridas[0].Tocaba) > enSalud {
			continue
		}
		l = append(l, informes.Hallazgo{Nivel: "revisar", Regla: "programada", Objeto: p.Puerto, Puerto: &p.Puerto, Que: "Un cambio programado no se hizo: " + ordenes.Nombre(p.Accion) + " en " + p.Puerto, Revisar: "El motivo está en Red › Programados",
			Textos: textos.Textos{"que": textos.T("hallazgo.programada.que", "accion", p.Accion, "puerto", p.Puerto), "revisar": textos.T("hallazgo.programada.revisar")}})
	}
	return l, err
}

// ConfirmarProgramada (1.16): una que entró al importar con aviso.
func (s *Servidor) ConfirmarProgramada(ctx context.Context, q api.ConfirmarProgramadaRequestObject) (api.ConfirmarProgramadaResponseObject, error) {
	p := de(ctx)
	x, err := s.Agenda.Confirmar(ctx, q.Programada, q.Params.XPin, o(q.Body.Confirmado, false), p.ses.Usuario, p.ses.Cuenta(), p.ip)
	if err != nil {
		return nil, err
	}
	r, err := s.Programada(x)
	return api.ConfirmarProgramada200JSONResponse(r), err
}
