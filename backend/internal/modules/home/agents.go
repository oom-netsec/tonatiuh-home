package home

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"tonatiuh/backend/internal/compat"

	"tonatiuh/backend/internal/mqtt"
	"tonatiuh/backend/internal/reading"
)

// Limits from agents.yaml.
const (
	maxBytesAgent = 16 << 10
	minAgent      = 30 * time.Second
	disksAgent    = 16
	servAgent     = 32
	hourAgent     = 10 * time.Minute
)

// AgentsTopic: everyone's (protocol v2); each agent publishes on its own. AgentsTopicV1: agents installed before 0.4 (protocol v1,
// in Spanish), read the same until 1.0.
const (
	AgentsTopic   = "tonatiuh/agent/+/state"
	AgentsTopicV1 = "tonatiuh/agente/+/estado"
)

var (
	agentTopic   = regexp.MustCompile(`^tonatiuh/agent/(agente-[0-9a-f]{32})/state$`)
	agentTopicV1 = regexp.MustCompile(`^tonatiuh/agente/(agente-[0-9a-f]{32})/estado$`)
)

// Agents receives over MQTT what the agents publish. It only subscribes and reads: nothing is sent to an agent.
type Agents struct {
	MQTT mqtt.Options
	Now  func() time.Time
}

// Run until cut off. It delivers the latest from each known agent; with no news, the same every minute (so it is known it is listening).
func (a Agents) Run(ctx context.Context, orders func() reading.Orders, deliver func(any, error)) error {
	x, err := mqtt.Connect(ctx, a.MQTT)
	if err != nil {
		return err
	}
	defer x.Close()
	if err := x.Subscribe(AgentsTopic); err != nil {
		return err
	}
	if err := x.Subscribe(AgentsTopicV1); err != nil {
		return err
	}
	var mu sync.Mutex
	last, taken, dropped := map[string]reading.AgentData{}, map[string]time.Time{}, map[string]int{}
	snapshot := func() []reading.AgentData {
		r := []reading.AgentData{}
		for _, o := range orders().Agents {
			d := last[o.User]
			if o.Pending || d.Read.Before(o.Since) { // arrived before the current credential was acknowledged: from the revoked one
				d = reading.AgentData{}
			}
			d.User, d.Device, d.Dropped = o.User, o.Device, dropped[o.User]
			r = append(r, d)
		}
		slices.SortFunc(r, func(p, q reading.AgentData) int { return strings.Compare(p.User, q.User) })
		return r
	}
	end := make(chan struct{})
	defer close(end)
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-end:
				return
			case <-t.C:
				mu.Lock()
				deliver(snapshot(), nil)
				mu.Unlock()
			}
		}
	}()
	return x.ReadWithBrand(func(topic string, d []byte, retained bool) {
		m, v1 := agentTopic.FindStringSubmatch(topic), false
		if m == nil {
			m, v1 = agentTopicV1.FindStringSubmatch(topic), true
		}
		ords := orders().Agents
		i := slices.IndexFunc(ords, func(o reading.OrderAgent) bool { return m != nil && o.User == m[1] })
		if i < 0 {
			return // from nobody (or revoked): not even counted
		}
		u, now := m[1], a.Now()
		mu.Lock()
		defer mu.Unlock()
		// pending: mosquitto doesn't apply the current credential yet; what arrives may be from the revoked one (or its unflagged retained message)
		if ords[i].Pending || retained || len(d) > maxBytesAgent || now.Sub(taken[u]) < minAgent { // retained: an old state (agents.yaml: retain false)
			dropped[u]++
		} else if r, err := readAgent(d, now, v1); err != nil {
			dropped[u]++
		} else {
			last[u], taken[u] = r, now
		}
		deliver(snapshot(), nil)
	})
}

// readAgent: what contract/agents.yaml lists; the rest is ignored, out of range is not known. A v1 message (Spanish field names, v 1)
// is read through compat, on the v1 topic only.
func readAgent(d []byte, now time.Time, v1 bool) (reading.AgentData, error) {
	version := 2
	if v1 {
		version = 1
		s, err := compat.JSON(string(d))
		if err != nil {
			return reading.AgentData{Read: now.UTC()}, errors.New("unreadable")
		}
		d = []byte(s)
	}
	var x struct {
		V     int    `json:"v"`
		Sent  string `json:"sent"`
		Cpu   any    `json:"cpu"`
		Ram   any    `json:"ram"`
		OnH   any    `json:"uptime_h"`
		Disks []struct {
			Name string `json:"name"`
			Pct  any    `json:"pct"`
		} `json:"disks"`
		Services []struct {
			Name   string `json:"name"`
			Active bool   `json:"active"`
		} `json:"services"`
		Os *struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"os"`
		Patches *struct {
			Pending  *int   `json:"pending"`
			Reviewed string `json:"reviewed"`
		} `json:"patches"`
	}
	r := reading.AgentData{Read: now.UTC()}
	if json.Unmarshal(d, &x) != nil || x.V != version {
		return r, errors.New("unreadable")
	}
	if _, es := x.Cpu.(string); es {
		return r, errors.New("unreadable")
	}
	r.CPU, r.RAM, r.OnH = numberOf(x.Cpu, 0, 100), numberOf(x.Ram, 0, 100), numberOf(x.OnH, 0, 1e6)
	if t, err := time.Parse(time.RFC3339, x.Sent); err == nil && (t.Sub(now) > hourAgent || now.Sub(t) > hourAgent) {
		r.ClockSuspect = true
	}
	for _, k := range x.Disks[:min(len(x.Disks), disksAgent)] {
		if n := reading.FromDevice(k.Name); n != "" {
			r.Disks = append(r.Disks, reading.Disk{Name: n, Pct: numberOf(k.Pct, 0, 100)})
		}
	}
	for _, s := range x.Services[:min(len(x.Services), servAgent)] {
		if n := reading.FromDevice(s.Name); n != "" {
			r.Services = append(r.Services, reading.AgentService{Name: n, Active: s.Active})
		}
	}
	if x.Os != nil {
		r.SO = reading.FromDevice(strings.TrimSpace(x.Os.Name + " " + x.Os.Version))
	}
	if p := x.Patches; p != nil {
		if p.Pending != nil && *p.Pending >= 0 && *p.Pending < 100000 {
			r.Patches = p.Pending
		}
		if t, err := time.Parse(time.RFC3339, p.Reviewed); err == nil {
			t = t.UTC()
			r.ReviewedPatches = &t
		}
	}
	return r, nil
}
