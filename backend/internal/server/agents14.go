package server

import (
	"context"

	"tonatiuh/backend/internal/agents"
	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/inventory"
)

// AgentsPort: the broker's TLS port, where the agents come in.
const AgentsPort = 8883

// currentDevice: one that exists and is not retired.
func (s *Server) currentDevice(id string) error {
	if e := s.Inventory.Snapshot().Device(id); e == nil || e.Stage == inventory.Retired {
		return fault.NotFound("That device doesn't exist").T("error.device.not_found")
	}
	return nil
}

// existsDevice: retired ones too (their credential can be seen and revoked).
func (s *Server) existsDevice(id string) error {
	if s.Inventory.Snapshot().Device(id) == nil {
		return fault.NotFound("That device doesn't exist").T("error.device.not_found")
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
	a, ok := s.Agents.From(q.Device)
	if !ok {
		if a, ok = s.Agents.Revoked(q.Device); !ok {
			return nil, fault.NotFound("This device has no agent").T("error.agent.none")
		}
	}
	r := api.Agent200JSONResponse{User: a.User, Topic: a.Topic, Created: a.Created, Rotated: a.Rotated, Revoked: a.Revoked, Broker: s.broker()}
	since, applied := s.Agents.Applied(q.Device)
	if d, there := s.LiveHub.Snapshot().Agents[q.Device]; there && applied && !d.Read.Before(since) { // what came before the acknowledgment may be from the revoked one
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
	s.LiveHub.ForgetAgent(q.Device) // the previous agent's data does not belong to this enrollment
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
