package server

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/sessions"
	"tonatiuh/backend/internal/texts"
	"tonatiuh/backend/internal/versions"
)

// reserved for those who don't administer: from the viewer, serial and documents; from the wall, the whole profile.
func reserved(role string) []string {
	switch role {
	case sessions.Admin:
		return nil
	case sessions.Viewer:
		return []string{"serial", "documents"}
	}
	return []string{"serial", "documents", "softwareOs", "softwareVersion", "purchase", "warranty", "labels"}
}

func noReservation(m map[string]any, role string) (removed bool) {
	for _, k := range reserved(role) {
		_, there := m[k]
		removed = removed || there
		delete(m, k)
	}
	return removed
}

// noJSONReservation of an inventory audit entry, which carries the whole device.
func noJSONReservation(what string, j *string, role string) *string {
	if j == nil || role == sessions.Admin || !strings.HasPrefix(what, "inventory: ") {
		return j
	}
	m := map[string]any{}
	if json.Unmarshal([]byte(*j), &m) != nil {
		return j // not a device
	}
	if !noReservation(m, role) {
		return j // as is
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	t := string(b)
	return &t
}

// token: the profile in the contract's shape, depending on who sees it. The wall gets nothing.
func (s *Server) token(r *api.Device, e *inventory.Device, role string) {
	if role == sessions.Wall {
		return
	}
	f, admin := e.Token, role == sessions.Admin
	et := append([]string{}, f.Labels...)
	r.SoftwareOs, r.SoftwareVersion, r.Purchase, r.Warranty, r.Labels = &f.OsSoftware, &f.SoftwareVersion, &f.Purchase, &f.Warranty, &et
	if len(f.Services) > 0 { // with none it is left out: old data looks the same
		r.WatchedServices = &f.Services
	}
	r.WarrantyDays = f.WarrantyDays(s.c.Now(), s.c.Timezone)
	if admin {
		l := []api.Document{}
		for _, d := range f.Documents {
			l = append(l, api.Document{Title: d.Title, Type: api.DocumentType(d.Type), Value: d.Value})
		}
		r.Serial, r.Documents = &f.Serial, &l
	}
	if x := s.Software.From(e.ID); x != nil {
		v := api.SoftwareReading{Os: text(x.Now["os"]), Version: text(x.Now["version"]), Model: text(x.Now["model"]), Source: api.VersionSource(x.Source), First: x.First, Last: x.Last}
		if admin {
			v.Serial = text(x.Now["serial"])
		}
		r.SoftwareReading = &v
	}
}

// fromToken: what is also searched with `q`.
func (s *Server) fromToken(e *inventory.Device, role string) string {
	if role == sessions.Wall {
		return ""
	}
	t := " " + strings.Join(e.Labels, " ")
	if role == sessions.Admin {
		t += " " + e.Serial
	}
	return t
}

func allCarries(e *inventory.Device, l []string) bool {
	for _, t := range l {
		if !slices.ContainsFunc(e.Labels, func(x string) bool { return inventory.SameLabel(x, strings.TrimSpace(t)) }) {
			return false
		}
	}
	return true
}

func (s *Server) Labels(context.Context, api.LabelsRequestObject) (api.LabelsResponseObject, error) {
	r, where := api.Labels200JSONResponse{}, map[string]int{}
	for _, e := range s.Inventory.Snapshot().Current() {
		for _, t := range e.Labels {
			k := strings.ToLower(t)
			i, there := where[k]
			if !there {
				i, where[k] = len(r), len(r)
				r = append(r, struct {
					Devices int    `json:"devices"`
					Label   string `json:"label"`
				}{Devices: 0, Label: t})
			}
			r[i].Devices++
		}
	}
	slices.SortFunc(r, func(a, b struct {
		Devices int    `json:"devices"`
		Label   string `json:"label"`
	}) int {
		return strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label))
	})
	return r, nil
}

// reads says whether there is a way to read a device of that type by itself.
var reads = []string{"switch", "controller", "ap", "server", "printer"}

func (s *Server) Versions(ctx context.Context, q api.VersionsRequestObject) (api.VersionsResponseObject, error) {
	e, err := s.find(q.Device)
	if err != nil {
		return nil, err
	}
	n, err := cursor(q.Params.Cursor)
	if err != nil {
		return nil, err
	}
	admin := de(ctx).ses.Role == sessions.Admin
	r := api.Versions200JSONResponse{Data: []api.VersionChange{}}
	no := func(m, k string) { r.UnreadReason, r.Texts = &m, inAPI(texts.Texts{"unreadReason": texts.T(k)}) }
	x := s.Software.From(e.ID)
	switch {
	case x == nil && slices.Contains(reads, e.Type):
		no("It has not been readable yet", "version.not_answering")
	case x == nil:
		no("This device is not read automatically: it is written by hand", "version.unreadable")
	case x.Now["version"] == "":
		no("It answers, but does not say", "version.not_stated")
	}
	written, err := s.Inventory.Written(ctx, e, "softwareOs", "softwareVersion", "serial")
	if err != nil {
		return nil, err
	}
	por := func(k string) *api.WrittenBy {
		if y, there := written[k]; there {
			return &api.WrittenBy{Who: y.Who, When: y.When}
		}
		return nil
	}
	r.Written.Os, r.Written.Version = por("softwareOs"), por("softwareVersion")
	if admin {
		r.Written.Serial = por("serial")
	}
	if x == nil {
		return r, nil
	}
	l := slices.DeleteFunc(slices.Clone(x.Changes), func(c versions.Change) bool { return c.Field == "serial" && !admin })
	if int(min(n, int64(len(l)))) > 0 {
		l = l[min(int(n), len(l)):]
	}
	const page = 50
	for i, c := range l {
		if i == page {
			t := strconv.FormatInt(n+page, 10)
			r.Next = &t
			break
		}
		r.Data = append(r.Data, api.VersionChange{Id: uid(c.ID), Device: uid(e.ID), Field: api.VersionChangeField(c.Field), Before: c.Before, After: c.After, When: c.When, Until: c.Until, Source: api.VersionSource(c.Source)})
	}
	return r, nil
}

// Match a reading with its device: by the MAC that has that address now (ARP or Wi-Fi) if known; otherwise, by the address it should
// have. With none or with several, nobody's. What was read before the device was enrolled belongs to another device (one it replaced,
// with the same IP).
func (s *Server) Match(v reading.Version) (string, bool) {
	ips := []string{v.IP}
	if v.IP == "" {
		ips = s.pi()
	}
	inv := s.Inventory.Snapshot()
	unique := func(l []*inventory.Device) *inventory.Device {
		l = slices.Compact(slices.DeleteFunc(l, func(e *inventory.Device) bool { return e == nil || e.Stage != inventory.InUse }))
		if len(l) != 1 {
			return nil
		}
		return l[0]
	}
	var byMAC, byIP []*inventory.Device
	now, _ := s.ipsNow()
	for m, l := range now {
		if slices.ContainsFunc(l, func(x string) bool { return slices.Contains(ips, x) }) {
			byMAC = append(byMAC, inv.FromMAC(m))
		}
	}
	for _, e := range inv.Current() {
		if slices.Contains(ips, s.LiveHub.IPOf(e)) {
			byIP = append(byIP, e)
		}
	}
	slices.SortFunc(byMAC, func(a, b *inventory.Device) int { return strings.Compare(id(a), id(b)) })
	e := unique(byMAC)
	if len(byMAC) == 0 {
		e = unique(byIP)
	}
	if e == nil {
		return "", false
	}
	if enroll, err := s.Inventory.Enroll(context.Background(), e.ID); err != nil || v.Read.Before(enroll) {
		return "", false
	}
	return e.ID, true
}

func id(e *inventory.Device) string {
	if e == nil {
		return ""
	}
	return e.ID
}

// Online returns a device's name and what it is called on the timeline.
func (s *Server) Online(id string) (name, device string) {
	e := s.Inventory.Snapshot().Device(id)
	if e == nil {
		return "", ""
	}
	switch e.Type {
	case "switch":
		return e.Name, "switch"
	case "controller":
		return e.Name, "ewc"
	}
	return e.Name, "other"
}
