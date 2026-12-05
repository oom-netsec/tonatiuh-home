package servidor

import (
	"context"
	"net/netip"
	"strings"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/auditoria"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/modulos/cisco"
	"tonatiuh/backend/internal/respaldos"
	"tonatiuh/backend/internal/textos"
)

var motivosAuditoria = map[string]string{
	auditoria.Fabrica:      "IOS no escribe el valor de fábrica: no se sabe cuál es en este",
	auditoria.DosRespaldos: "Hace falta también la configuración de arranque",
	auditoria.NoSeVe:       "Eso no sale en la configuración",
	auditoria.NoReconocido: "Hay algo en la configuración que esta regla no reconoce",
}

// puertosAuditados: lo que se sabe de cada puerto además de su configuración. Nulo si no se ha leído el switch.
func (s *Servidor) puertosAuditados() map[string]auditoria.Puerto {
	f, inv := s.Vivo.Foto(), s.Inventario.Foto()
	if f.Switch == nil || s.c.Ahora().Sub(f.SwitchLeido) > fotoVieja {
		return nil
	}
	deRed := map[string]bool{"router": true, "modem": true, "switch": true}
	r := map[string]auditoria.Puerto{}
	for _, p := range f.Puertos() {
		x := auditoria.Puerto{Arriba: p.Estado == "arriba", Intocable: prohibido(p.Puerto)}
		if p.Estado == "abajo" && p.CambioHaceS != nil {
			x.CaidoS = *p.CambioHaceS
		}
		if p.Vecino != nil {
			x.EsAP = inv.DeAP(cisco.NombreAP(p.Vecino.Nombre)) != nil
			x.DeRed = !x.EsAP
		}
		for _, m := range p.MACs {
			e := inv.DeMAC(m.MAC)
			x.DeRed = x.DeRed || e != nil && deRed[e.Tipo]
			x.Final = len(p.MACs) == 1 && e != nil && !deRed[e.Tipo] && e.Tipo != "ap" && p.Vecino == nil
		}
		r[p.Puerto] = x
	}
	return r
}

// pi: con qué direcciones se llega al servidor.
func (s *Servidor) pi() (l []string) {
	for _, h := range s.c.Hosts {
		if ip, err := netip.ParseAddr(h); err == nil && ip.Is4() {
			l = append(l, h)
		}
	}
	return l
}

func (s *Servidor) auditar(ctx context.Context) (respaldos.Cruda, []auditoria.Resultado, error) {
	c, err := s.Respaldos.Config(ctx, lectura.Switch, false, "")
	if err != nil || len(c.Renglones) == 0 {
		return c, nil, err
	}
	return c, auditoria.Revisar(auditoria.Datos{Renglones: c.Renglones, Tapados: c.Tapados, Puertos: s.puertosAuditados(), Pi: s.pi(), Protegidos: s.protegidosAuditados()}), nil
}

// Auditoria de la última configuración guardada. Solo el switch: el EWC no tiene reglas probadas.
func (s *Servidor) Auditoria(ctx context.Context, _ api.AuditoriaRequestObject) (api.AuditoriaResponseObject, error) {
	c, l, err := s.auditar(ctx)
	if err != nil {
		return nil, err
	}
	nombre := ""
	for _, e := range respaldos.Equipos {
		if e.ID == lectura.Switch {
			nombre = e.Nombre
		}
	}
	m := map[string]any{"equipo": lectura.Switch, "nombre": nombre, "respaldo": texto(c.ID), "tomado": noCero(c.Tomado), "calificacion": nil, "motivo": nil, "revisadas": 0, "total": len(auditoria.Reglas), "cumplen": 0}
	hs, no, tt := []map[string]any{}, []map[string]any{}, textos.Textos{}
	if l == nil {
		m["motivo"], tt["motivo"] = "Todavía no hay un respaldo", textos.T("auditoria.motivo.sin_respaldo")
	} else {
		mudos, err := s.Silencios.De(ctx, lectura.Switch)
		if err != nil {
			return nil, err
		}
		revisadas, cumplen, nota := auditoria.Cuenta(l, func(h auditoria.Hallazgo) bool { return mudos[h.ID].Huella == h.Huella })
		m["revisadas"], m["cumplen"], m["calificacion"] = revisadas, cumplen, nota
		if nota == nil {
			m["motivo"], tt["motivo"] = "No se pudo revisar ninguna regla", textos.T("auditoria.motivo.nada_revisado")
		}
		for _, r := range l {
			if r.Motivo != "" {
				no = append(no, map[string]any{"regla": r.ID, "que": r.Titulo, "motivo": motivosAuditoria[r.Motivo], "textos": enAPI(textos.Textos{"que": textos.T(r.ClaveTitulo), "motivo": textos.T(r.Motivo)})})
			}
			for _, h := range r.Hallazgos {
				var mudo any
				if x := mudos[h.ID]; x.Huella == h.Huella { // si los renglones cambiaron, es otra cosa
					mudo = map[string]any{"motivo": x.Motivo, "quien": x.Quien, "cuando": x.Cuando}
				}
				lineas := []map[string]any{}
				for _, x := range h.Lineas {
					lineas = append(lineas, map[string]any{"n": x.N, "texto": x.Texto})
				}
				hs = append(hs, map[string]any{"id": h.ID, "regla": r.ID, "gravedad": r.Gravedad, "que": r.Titulo, "porque": r.Porque, "objeto": h.Objeto, "puerto": texto(h.Puerto), "bloque": texto(h.Bloque), "lineas": lineas, "falta": h.Falta,
					"comando": h.Comando, "revisar": nil, "plantilla": texto(h.Plantilla), "silenciado": mudo, "textos": enAPI(textos.Textos{"que": textos.T(r.ClaveTitulo), "porque": textos.T(r.ClavePorque)})})
			}
		}
	}
	if m["hallazgos"], m["noSeSabe"] = hs, no; len(tt) > 0 {
		m["textos"] = enAPI(tt)
	}
	return pasar[api.Auditoria200JSONResponse]([]any{m})
}

func sinHallazgo() error {
	return fallo.NoExiste("Ese hallazgo no existe").T("error.auditoria.no_existe")
}

// SilenciarHallazgo que hoy existe.
func (s *Servidor) SilenciarHallazgo(ctx context.Context, q api.SilenciarHallazgoRequestObject) (api.SilenciarHallazgoResponseObject, error) {
	if q.Equipo != lectura.Switch {
		return nil, sinHallazgo()
	}
	_, l, err := s.auditar(ctx)
	if err != nil {
		return nil, err
	}
	motivo := strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return ' '
		}
		return r
	}, q.Body.Motivo))
	if len([]rune(motivo)) < 3 {
		return nil, fallo.Invalido("motivo", "Petición inválida").T("error.peticion.forma")
	}
	for _, r := range l {
		for _, h := range r.Hallazgos {
			if h.ID != q.Hallazgo {
				continue
			}
			p := de(ctx)
			err := s.Silencios.Poner(ctx, q.Equipo, h.ID, h.Huella, motivo, p.ses.Usuario, p.ip)
			if err == nil {
				s.Cambio("auditoria", q.Equipo)
			}
			return api.SilenciarHallazgo204Response{}, err
		}
	}
	return nil, sinHallazgo()
}

// OirHallazgo: también uno que ya no existe, para limpiar.
func (s *Servidor) OirHallazgo(ctx context.Context, q api.OirHallazgoRequestObject) (api.OirHallazgoResponseObject, error) {
	p := de(ctx)
	err := s.Silencios.Quitar(ctx, q.Equipo, q.Hallazgo, p.ses.Usuario, p.ip)
	if err == nil {
		s.Cambio("auditoria", q.Equipo)
	}
	return api.OirHallazgo204Response{}, err
}

// Cambio avisa que hay que volver a pedir algo que no es del inventario (auditoría, línea de tiempo).
func (s *Servidor) Cambio(objeto, id string) {
	s.Eventos.Publicar("inventario", map[string]any{"objeto": objeto, "id": id, "revision": 0})
}

// protegidosAuditados: los de protegidos.json del switch principal, con el ifIndex que leyó el recolector. Sin lista, ninguno.
func (s *Servidor) protegidosAuditados() map[string]auditoria.Protegido {
	r := map[string]auditoria.Protegido{}
	prot := s.Acciones.Protegidos()
	for _, p := range s.Vivo.Foto().Puertos() {
		if x, hay := prot[p.Puerto]; hay {
			r[p.Puerto] = auditoria.Protegido{IfIndex: p.IfIndex, N: p.N, Bloquea: x.Bloquea}
		}
	}
	return r
}
