package servidor

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/informes"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/linea"
	"tonatiuh/backend/internal/programadas"
	"tonatiuh/backend/internal/respaldos"
	"tonatiuh/backend/internal/syslogred"
	"tonatiuh/backend/internal/textos"
)

const maxCambios = 50 // de la línea de tiempo, en un reporte

var topeIncidentes = 8 * time.Second // lo que un reporte lee de syslog

func (s *Servidor) meses(ctx context.Context) ([]informes.Mes, error) {
	return recordar(&s.memo, "meses", time.Minute, func() ([]informes.Mes, error) { return s.informe().Meses(context.WithoutCancel(ctx)) })
}

func (s *Servidor) Reportes(ctx context.Context, _ api.ReportesRequestObject) (api.ReportesResponseObject, error) {
	l, err := s.meses(ctx)
	if err != nil {
		return nil, err
	}
	return pasar[api.Reportes200JSONResponse](l)
}

func (s *Servidor) Reporte(ctx context.Context, q api.ReporteRequestObject) (api.ReporteResponseObject, error) {
	l, err := s.meses(ctx)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(l, func(m informes.Mes) bool { return m.Mes == q.Mes })
	if i < 0 {
		return nil, fallo.NoExiste("De ese mes no hay datos").T("error.reporte.no_hay")
	}
	return recordar(&s.memo, "reporte "+q.Mes, 10*time.Minute, func() (api.Reporte200JSONResponse, error) {
		r, err := s.reporte(ctx, l[i]) // quien se va corta la lectura; lo que no acabó no se recuerda
		return api.Reporte200JSONResponse(r), err
	})
}

type cuenta struct{ hechas, fallidas int }

func (s *Servidor) reporte(ctx context.Context, m informes.Mes) (r api.Reporte, err error) {
	ahora := s.c.Ahora()
	ini, fin := time.Unix(m.Ini, 0), time.Unix(m.Fin, 0)
	hasta := fin
	if hasta.After(ahora) {
		hasta = ahora
	}
	b := s.informe()
	puertos := s.Vivo.Foto().Puertos()
	x, err := b.Mensual(ctx, m, func(p string) string {
		i := slices.IndexFunc(puertos, func(y lectura.Puerto) bool { return y.Puerto == p })
		if i < 0 {
			return ""
		}
		return puertos[i].Descripcion
	}, s.unicos(puertos))
	if err != nil {
		return r, err
	}
	incidentes, err := s.incidentesDe(ctx, m, hasta, puertos)
	if err != nil {
		return r, err
	}
	cambios, err := s.cambiosDe(ctx, ini, hasta)
	if err != nil {
		return r, err
	}
	cambios["cobertura"] = x.CInternet
	respaldos, err := s.respaldosDe(ctx, ini, hasta)
	if err != nil {
		return r, err
	}
	internet := map[string]any{"disponibilidad": nil, "minutos": nil, "sinInternet": nil, "porProveedor": nil, "enCasa": nil, "latenciaMs": x.Internet.Latencia, "bajadaMbps": x.Internet.Bajada, "subidaMbps": x.Internet.Subida, "cobertura": x.CInternet}
	if p := x.Internet; x.Medido {
		internet["disponibilidad"], internet["minutos"], internet["sinInternet"] = p.Disponibilidad, p.Minutos, p.SinInternet
		if x.Proveedor {
			internet["porProveedor"], internet["enCasa"] = p.PorProveedor, p.EnCasa
		}
	}
	caidas := map[string]any{"total": x.TotalCaidas, "lista": x.Caidas, "corta": x.TotalCaidas > len(x.Caidas), "cobertura": x.CInternet}
	if !x.Medido {
		caidas["total"], caidas["lista"], caidas["corta"] = nil, []any{}, false
	}
	return pasar[api.Reporte](map[string]any{"mes": m.Mes, "zona": s.c.Zona.String(), "desde": ini.UTC(), "hasta": hasta.UTC(), "completo": m.Completo, "dias": x.Dias, "internet": internet,
		"caidas":  caidas,
		"consumo": map[string]any{"bajadaGb": x.Bajada, "subidaGb": x.Subida, "puertos": x.Puertos, "cobertura": x.CConsumo, "coberturaPuertos": x.CPuertos},
		"energia": map[string]any{"kwh": x.KWh, "cobertura": x.CKWh}, "cambios": cambios,
		"salud": map[string]any{"incidentes": incidentes, "equipos": x.Equipos, "cobertura": x.CSucesos}, "respaldos": respaldos})
}

// unicos: el equipo que hoy está solo en su puerto.
func (s *Servidor) unicos(puertos []lectura.Puerto) map[string]string {
	r, inv := map[string]string{}, s.Inventario.Foto()
	for _, p := range puertos {
		ids := map[string]bool{}
		for _, x := range p.MACs {
			if e := inv.DeMAC(x.MAC); e != nil {
				ids[e.ID] = true
			}
		}
		if p.Vecino != nil {
			if e := inv.DeAP(p.Vecino.Nombre); e != nil {
				ids = map[string]bool{e.ID: true}
			}
		}
		if len(ids) == 1 {
			for id := range ids {
				r[p.Puerto] = id
			}
		}
	}
	return r
}

func (s *Servidor) incidentesDe(ctx context.Context, m informes.Mes, hasta time.Time, puertos []lectura.Puerto) ([]map[string]any, error) {
	lee, fin := context.WithTimeout(ctx, topeIncidentes)
	defer fin()
	ms, err := syslogred.Entre(lee, s.c.Syslog, time.Unix(m.Ini, 0).In(s.c.Zona), hasta.In(s.c.Zona), informes.PatronesIncidentes...)
	if err != nil {
		if ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) { // no se alcanzó a leer: no se sabe
			return nil, nil
		}
		return nil, err
	}
	b := s.informe()
	b.Hoy = hasta
	dias := int((hasta.Unix()-m.Ini)/86400) + 1
	a, err := s.Acciones.Hechas(ctx, m.Ini)
	if err != nil {
		return nil, err
	}
	l, err := b.Incidentes(ctx, dias, puertos, ms, a)
	if err != nil {
		return nil, err
	}
	n, causas := map[string]int{}, []string{}
	for _, i := range l {
		if i.Inicio < m.Ini {
			continue
		}
		if n[i.Causa]++; n[i.Causa] == 1 {
			causas = append(causas, i.Causa)
		}
	}
	slices.SortStableFunc(causas, func(a, b string) int { return cmp.Compare(n[b], n[a]) })
	r := []map[string]any{}
	for _, c := range causas {
		r = append(r, map[string]any{"causa": c, "total": n[c]})
	}
	return r, nil
}

func (s *Servidor) cambiosDe(ctx context.Context, ini, hasta time.Time) (map[string]any, error) {
	tope := time.Now().Add(topeLinea)
	_, leido, err := s.configs.entre(ctx, s.c.Syslog, ini.In(s.c.Zona), hasta.In(s.c.Zona), s.c.Ahora().In(s.c.Zona), tope)
	if err != nil {
		return nil, err
	}
	l, err := s.tramo(ctx, ini, hasta, tope)
	if err != nil {
		return nil, err
	}
	l = slices.DeleteFunc(slices.Clone(l), func(c linea.Cambio) bool { return c.Tipo == "efecto" })
	n, lista := map[string]int{}, []map[string]any{}
	for _, c := range l {
		n[c.Tipo]++
		if len(lista) < maxCambios {
			lista = append(lista, map[string]any{"cuando": c.Orden().UTC(), "que": c.Que, "quien": c.Quien, "tipo": c.Tipo, "textos": enAPI(textos.Textos{"que": c.T})})
		}
	}
	as, err := s.Acciones.Entre(ctx, ini, hasta)
	if err != nil {
		return nil, err
	}
	por, orden := map[string]*cuenta{}, []string{}
	planes := map[string]bool{}
	for _, a := range as {
		if a.Plan != "" {
			planes[a.Plan] = true
			continue
		}
		if por[a.Accion] == nil {
			por[a.Accion] = &cuenta{}
			orden = append(orden, a.Accion)
		}
		if a.Fallo {
			por[a.Accion].fallidas++
		} else {
			por[a.Accion].hechas++
		}
	}
	acciones := []map[string]any{}
	for _, k := range orden {
		acciones = append(acciones, map[string]any{"accion": k, "hechas": por[k].hechas, "fallidas": por[k].fallidas})
	}
	ps, err := s.Agenda.Lista(ctx)
	if err != nil {
		return nil, err
	}
	pr := map[string]int{}
	for _, p := range ps {
		for _, c := range p.Corridas {
			if !c.Tocaba.Before(ini) && c.Tocaba.Before(hasta) {
				pr[c.Resultado]++
			}
		}
	}
	var configuracion *int // sin leer todo el mes no se sabe
	if k := n["sesion"] + n["renglones"]; !leido.After(ini) {
		configuracion = &k
	}
	return map[string]any{"acciones": acciones, "planes": len(planes), "lista": lista, "corta": len(l) > len(lista), "inventario": n["inventario"], "configuracion": configuracion,
		"programadas": map[string]any{"hechas": pr[programadas.Hecha], "fallidas": pr[programadas.Fallo], "noHechas": pr[programadas.NoSeHizo]}}, nil
}

func (s *Servidor) respaldosDe(ctx context.Context, ini, hasta time.Time) ([]map[string]any, error) {
	l, err := s.Respaldos.Lista(ctx)
	if err != nil {
		return nil, err
	}
	r := []map[string]any{}
	for _, e := range l {
		n := 0
		var ultimo *time.Time
		for _, x := range e.Respaldos {
			if t := x.Tomado.UTC(); !t.Before(ini) && t.Before(hasta) {
				if n++; ultimo == nil || t.After(*ultimo) {
					ultimo = &t
				}
			}
		}
		var total *int
		if !ini.Before(s.c.Ahora().AddDate(0, -respaldos.Meses, 0)) { // más atrás ya se podaron
			total = &n
		}
		r = append(r, map[string]any{"equipo": e.ID, "nombre": e.Nombre, "total": total, "ultimo": ultimo})
	}
	return r, nil
}
