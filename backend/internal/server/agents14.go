package server

import (
	"context"

	"tonatiuh/backend/internal/agents"
	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/inventory"
)

// PuertoAgentes: el del broker con TLS, por donde entran los agentes.
const AgentsPort = 8883

// equipoVigente: el que existe y no está retirado.
func (s *Server) currentDevice(id string) error {
	if e := s.Inventory.Snapshot().Device(id); e == nil || e.Stage == inventory.Retired {
		return fault.NotFound("Ese equipo no existe").T("error.equipo.no_existe")
	}
	return nil
}

// equipoExiste: también retirado (su credencial se puede ver y revocar).
func (s *Server) existsDevice(id string) error {
	if s.Inventory.Snapshot().Device(id) == nil {
		return fault.NotFound("Ese equipo no existe").T("error.equipo.no_existe")
	}
	return nil
}

func (s *Server) broker() api.BrokerState {
	if s.Agents.Pending() {
		return api.BrokerStatePending
	}
	return api.BrokerStateApplied
}

func (s *Server) newAgent(a agents.Agent, c string) api.NewAgent {
	return api.NewAgent{User: a.User, Password: c, Topic: a.Topic, Port: AgentsPort, Broker: s.broker()}
}

func (s *Server) Agent(_ context.Context, q api.AgentRequestObject) (api.AgentResponseObject, error) {
	if err := s.existsDevice(q.Device); err != nil {
		return nil, err
	}
	a, ok := s.Agents.De(q.Device)
	if !ok {
		if a, ok = s.Agents.Revoked(q.Device); !ok {
			return nil, fault.NotFound("Este equipo no tiene agente").T("error.agente.no_hay")
		}
	}
	r := api.Agent200JSONResponse{User: a.User, Topic: a.Topic, Created: a.Created, Rotated: a.Rotated, Revoked: a.Revoked, Broker: s.broker()}
	since, applied := s.Agents.Applied(q.Device)
	if d, there := s.LiveHub.Snapshot().Agents[q.Device]; there && applied && !d.Read.Before(since) { // lo de antes del acuse puede ser del revocado
		r.Last, r.Dropped = notZero(d.Read), d.Dropped
	}
	return r, nil
}

func (s *Server) CreateAgent(ctx context.Context, q api.CreateAgentRequestObject) (api.CreateAgentResponseObject, error) {
	if err := s.currentDevice(q.Device); err != nil {
		return nil, err
	}
	p := de(ctx)
	a, c, err := s.Agents.Create(ctx, q.Device, p.ses.User, p.ip)
	if err != nil {
		return nil, err
	}
	s.LiveHub.ForgetAgent(q.Device) // lo del agente anterior no es de esta alta
	return api.CreateAgent201JSONResponse(s.newAgent(a, c)), nil
}

func (s *Server) RotateAgent(ctx context.Context, q api.RotateAgentRequestObject) (api.RotateAgentResponseObject, error) {
	if err := s.currentDevice(q.Device); err != nil {
		return nil, err
	}
	p := de(ctx)
	a, c, err := s.Agents.Rotate(ctx, q.Device, p.ses.User, p.ip)
	if err != nil {
		return nil, err
	}
	return api.RotateAgent200JSONResponse(s.newAgent(a, c)), nil
}

func (s *Server) RevokeAgent(ctx context.Context, q api.RevokeAgentRequestObject) (api.RevokeAgentResponseObject, error) {
	if err := s.existsDevice(q.Device); err != nil {
		return nil, err
	}
	p := de(ctx)
	if err := s.Agents.Revoke(ctx, q.Device, p.ses.User, p.ip); err != nil {
		return nil, err
	}
	s.LiveHub.ForgetAgent(q.Device)
	return api.RevokeAgent202JSONResponse{Broker: s.broker()}, nil
}
