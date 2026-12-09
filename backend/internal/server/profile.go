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

// reservados para quien no administra: al lector, serie y documentos; a la pared, toda la ficha.
func reserved(role string) []string {
	switch role {
	case sessions.Admin:
		return nil
	case sessions.Viewer:
		return []string{"serie", "documentos"}
	}
	return []string{"serie", "documentos", "softwareSO", "softwareVersion", "compra", "garantia", "etiquetas"}
}

func noReservation(m map[string]any, role string) (removed bool) {
	for _, k := range reserved(role) {
		_, there := m[k]
		removed = removed || there
		delete(m, k)
	}
	return removed
}

// sinReservaJSON de un asiento del inventario, que lleva el equipo entero.
func noJSONReservation(what string, j *string, role string) *string {
	if j == nil || role == sessions.Admin || !strings.HasPrefix(what, "inventario: ") {
		return j
	}
	m := map[string]any{}
	if json.Unmarshal([]byte(*j), &m) != nil {
		return j // no es un equipo
	}
	if !noReservation(m, role) {
		return j // tal cual
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	t := string(b)
	return &t
}

// ficha en la forma del contrato, según quién la ve. A la pared no le llega nada.
func (s *Server) token(r *api.Device, e *inventory.Device, role string) {
	if role == sessions.Wall {
		return
	}
	f, admin := e.Token, role == sessions.Admin
	et := append([]string{}, f.Labels...)
	r.SoftwareOs, r.SoftwareVersion, r.Purchase, r.Warranty, r.Labels = &f.OsSoftware, &f.SoftwareVersion, &f.Purchase, &f.Warranty, &et
	if len(f.Services) > 0 { // sin ninguno no va: lo viejo se ve igual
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
	if x := s.Software.De(e.ID); x != nil {
		v := api.SoftwareReading{Os: text(x.Now["so"]), Version: text(x.Now["version"]), Model: text(x.Now["modelo"]), Source: api.VersionSource(x.Source), First: x.First, Last: x.Last}
		if admin {
			v.Serial = text(x.Now["serie"])
		}
		r.SoftwareReading = &v
	}
}

// deFicha lo que también se busca con `q`.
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
					Devices int    `json:"equipos"`
					Label   string `json:"etiqueta"`
				}{0, t})
			}
			r[i].Devices++
		}
	}
	slices.SortFunc(r, func(a, b struct {
		Devices int    `json:"equipos"`
		Label   string `json:"etiqueta"`
	}) int {
		return strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label))
	})
	return r, nil
}

// seLee dice si hay con qué leer solo a un equipo de ese tipo.
var reads = []string{"switch", "controlador", "ap", "servidor", "impresora"}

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
	not := func(m, k string) { r.UnreadReason, r.Texts = &m, inAPI(texts.Texts{"leidoNo": texts.T(k)}) }
	x := s.Software.De(e.ID)
	switch {
	case x == nil && slices.Contains(reads, e.Type):
		not("Todavía no se ha podido leer", "version.no_contesta")
	case x == nil:
		not("Este equipo no se lee solo: se escribe a mano", "version.no_se_lee")
	case x.Now["version"] == "":
		not("Contesta, pero no lo dice", "version.no_lo_dice")
	}
	written, err := s.Inventory.Written(ctx, e, "softwareSO", "softwareVersion", "serie")
	if err != nil {
		return nil, err
	}
	por := func(k string) *api.WrittenBy {
		if and, there := written[k]; there {
			return &api.WrittenBy{Who: and.Who, When: and.When}
		}
		return nil
	}
	r.Written.Os, r.Written.Version = por("softwareSO"), por("softwareVersion")
	if admin {
		r.Written.Serial = por("serie")
	}
	if x == nil {
		return r, nil
	}
	l := slices.DeleteFunc(slices.Clone(x.Changes), func(c versions.Change) bool { return c.Field == "serie" && !admin })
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

// Casar una lectura con su equipo: por la MAC que tiene esa dirección ahora (ARP o Wi-Fi) si se sabe; si no, por la dirección que debe tener.
// Con ninguno o con varios, de nadie. Lo leído antes del alta del equipo es de otro aparato (uno que reemplazó, con la misma IP).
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

// EnLinea el nombre de un equipo y cómo se llama en la línea de tiempo.
func (s *Server) Online(id string) (name, device string) {
	e := s.Inventory.Snapshot().Device(id)
	if e == nil {
		return "", ""
	}
	switch e.Type {
	case "switch":
		return e.Name, "switch"
	case "controlador":
		return e.Name, "ewc"
	}
	return e.Name, "otro"
}
