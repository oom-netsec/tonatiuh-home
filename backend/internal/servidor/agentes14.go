package servidor

import (
	"context"

	"tonatiuh/backend/internal/agentes"
	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/inventario"
)

// PuertoAgentes: el del broker con TLS, por donde entran los agentes (1.14).
const PuertoAgentes = 8883

// equipoVigente: el que existe y no está retirado.
func (s *Servidor) equipoVigente(id string) error {
	if e := s.Inventario.Foto().Equipo(id); e == nil || e.Etapa == inventario.Retirado {
		return fallo.NoExiste("Ese equipo no existe").T("error.equipo.no_existe")
	}
	return nil
}

// equipoExiste: también retirado (su credencial se puede ver y revocar).
func (s *Servidor) equipoExiste(id string) error {
	if s.Inventario.Foto().Equipo(id) == nil {
		return fallo.NoExiste("Ese equipo no existe").T("error.equipo.no_existe")
	}
	return nil
}

func (s *Servidor) broker() api.EstadoBroker {
	if s.Agentes.Pendiente() {
		return api.EstadoBrokerPendiente
	}
	return api.EstadoBrokerAplicado
}

func (s *Servidor) agenteNuevo(a agentes.Agente, c string) api.AgenteNuevo {
	return api.AgenteNuevo{Usuario: a.Usuario, Contrasena: c, Tema: a.Tema, Puerto: PuertoAgentes, Broker: s.broker()}
}

func (s *Servidor) Agente(_ context.Context, q api.AgenteRequestObject) (api.AgenteResponseObject, error) {
	if err := s.equipoExiste(q.Equipo); err != nil {
		return nil, err
	}
	a, ok := s.Agentes.De(q.Equipo)
	if !ok {
		if a, ok = s.Agentes.Revocado(q.Equipo); !ok {
			return nil, fallo.NoExiste("Este equipo no tiene agente").T("error.agente.no_hay")
		}
	}
	r := api.Agente200JSONResponse{Usuario: a.Usuario, Tema: a.Tema, Creado: a.Creado, Rotado: a.Rotado, Revocado: a.Revocado, Broker: s.broker()}
	desde, aplicada := s.Agentes.Aplicado(q.Equipo)
	if d, hay := s.Vivo.Foto().Agentes[q.Equipo]; hay && aplicada && !d.Leido.Before(desde) { // lo de antes del acuse puede ser del revocado (1.16)
		r.Ultimo, r.Descartados = noCero(d.Leido), d.Descartados
	}
	return r, nil
}

func (s *Servidor) CrearAgente(ctx context.Context, q api.CrearAgenteRequestObject) (api.CrearAgenteResponseObject, error) {
	if err := s.equipoVigente(q.Equipo); err != nil {
		return nil, err
	}
	p := de(ctx)
	a, c, err := s.Agentes.Crear(ctx, q.Equipo, p.ses.Usuario, p.ip)
	if err != nil {
		return nil, err
	}
	s.Vivo.OlvidarAgente(q.Equipo) // lo del agente anterior no es de esta alta (1.16)
	return api.CrearAgente201JSONResponse(s.agenteNuevo(a, c)), nil
}

func (s *Servidor) RotarAgente(ctx context.Context, q api.RotarAgenteRequestObject) (api.RotarAgenteResponseObject, error) {
	if err := s.equipoVigente(q.Equipo); err != nil {
		return nil, err
	}
	p := de(ctx)
	a, c, err := s.Agentes.Rotar(ctx, q.Equipo, p.ses.Usuario, p.ip)
	if err != nil {
		return nil, err
	}
	return api.RotarAgente200JSONResponse(s.agenteNuevo(a, c)), nil
}

func (s *Servidor) RevocarAgente(ctx context.Context, q api.RevocarAgenteRequestObject) (api.RevocarAgenteResponseObject, error) {
	if err := s.equipoExiste(q.Equipo); err != nil {
		return nil, err
	}
	p := de(ctx)
	if err := s.Agentes.Revocar(ctx, q.Equipo, p.ses.Usuario, p.ip); err != nil {
		return nil, err
	}
	s.Vivo.OlvidarAgente(q.Equipo)
	return api.RevocarAgente202JSONResponse{Broker: s.broker()}, nil
}
