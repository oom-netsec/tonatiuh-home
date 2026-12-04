package servidor

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/sesiones"
	"tonatiuh/backend/internal/textos"
	"tonatiuh/backend/internal/versiones"
)

// reservados para quien no administra: al lector, serie y documentos; a la pared, toda la ficha.
func reservados(rol string) []string {
	switch rol {
	case sesiones.Admin:
		return nil
	case sesiones.Lector:
		return []string{"serie", "documentos"}
	}
	return []string{"serie", "documentos", "softwareSO", "softwareVersion", "compra", "garantia", "etiquetas"}
}

func sinReserva(m map[string]any, rol string) (quito bool) {
	for _, k := range reservados(rol) {
		_, hay := m[k]
		quito = quito || hay
		delete(m, k)
	}
	return quito
}

// sinReservaJSON de un asiento del inventario, que lleva el equipo entero.
func sinReservaJSON(que string, j *string, rol string) *string {
	if j == nil || rol == sesiones.Admin || !strings.HasPrefix(que, "inventario: ") {
		return j
	}
	m := map[string]any{}
	if json.Unmarshal([]byte(*j), &m) != nil {
		return j // no es un equipo
	}
	if !sinReserva(m, rol) {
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
func (s *Servidor) ficha(r *api.Equipo, e *inventario.Equipo, rol string) {
	if rol == sesiones.Pared {
		return
	}
	f, admin := e.Ficha, rol == sesiones.Admin
	et := append([]string{}, f.Etiquetas...)
	r.SoftwareSO, r.SoftwareVersion, r.Compra, r.Garantia, r.Etiquetas = &f.SoftwareSO, &f.SoftwareVersion, &f.Compra, &f.Garantia, &et
	if len(f.Servicios) > 0 { // sin ninguno no va: lo de antes de 1.14 se ve igual
		r.ServiciosVigilados = &f.Servicios
	}
	r.GarantiaDias = f.DiasDeGarantia(s.c.Ahora(), s.c.Zona)
	if admin {
		l := []api.Documento{}
		for _, d := range f.Documentos {
			l = append(l, api.Documento{Titulo: d.Titulo, Tipo: api.DocumentoTipo(d.Tipo), Valor: d.Valor})
		}
		r.Serie, r.Documentos = &f.Serie, &l
	}
	if x := s.Software.De(e.ID); x != nil {
		v := api.SoftwareLeido{So: texto(x.Ahora["so"]), Version: texto(x.Ahora["version"]), Modelo: texto(x.Ahora["modelo"]), Fuente: api.FuenteVersion(x.Fuente), Primera: x.Primera, Ultima: x.Ultima}
		if admin {
			v.Serie = texto(x.Ahora["serie"])
		}
		r.SoftwareLeido = &v
	}
}

// deFicha lo que también se busca con `q`.
func (s *Servidor) deFicha(e *inventario.Equipo, rol string) string {
	if rol == sesiones.Pared {
		return ""
	}
	t := " " + strings.Join(e.Etiquetas, " ")
	if rol == sesiones.Admin {
		t += " " + e.Serie
	}
	return t
}

func llevaTodas(e *inventario.Equipo, l []string) bool {
	for _, t := range l {
		if !slices.ContainsFunc(e.Etiquetas, func(x string) bool { return inventario.MismaEtiqueta(x, strings.TrimSpace(t)) }) {
			return false
		}
	}
	return true
}

func (s *Servidor) Etiquetas(context.Context, api.EtiquetasRequestObject) (api.EtiquetasResponseObject, error) {
	r, donde := api.Etiquetas200JSONResponse{}, map[string]int{}
	for _, e := range s.Inventario.Foto().Vigentes() {
		for _, t := range e.Etiquetas {
			k := strings.ToLower(t)
			i, hay := donde[k]
			if !hay {
				i, donde[k] = len(r), len(r)
				r = append(r, struct {
					Equipos  int    `json:"equipos"`
					Etiqueta string `json:"etiqueta"`
				}{0, t})
			}
			r[i].Equipos++
		}
	}
	slices.SortFunc(r, func(a, b struct {
		Equipos  int    `json:"equipos"`
		Etiqueta string `json:"etiqueta"`
	}) int {
		return strings.Compare(strings.ToLower(a.Etiqueta), strings.ToLower(b.Etiqueta))
	})
	return r, nil
}

// seLee dice si hay con qué leer solo a un equipo de ese tipo.
var seLee = []string{"switch", "controlador", "ap", "servidor", "impresora"}

func (s *Servidor) Versiones(ctx context.Context, q api.VersionesRequestObject) (api.VersionesResponseObject, error) {
	e, err := s.hallar(q.Equipo)
	if err != nil {
		return nil, err
	}
	n, err := cursor(q.Params.Cursor)
	if err != nil {
		return nil, err
	}
	admin := de(ctx).ses.Rol == sesiones.Admin
	r := api.Versiones200JSONResponse{Datos: []api.CambioVersion{}}
	no := func(m, k string) { r.LeidoNo, r.Textos = &m, enAPI(textos.Textos{"leidoNo": textos.T(k)}) }
	x := s.Software.De(e.ID)
	switch {
	case x == nil && slices.Contains(seLee, e.Tipo):
		no("Todavía no se ha podido leer", "version.no_contesta")
	case x == nil:
		no("Este equipo no se lee solo: se escribe a mano", "version.no_se_lee")
	case x.Ahora["version"] == "":
		no("Contesta, pero no lo dice", "version.no_lo_dice")
	}
	escrito, err := s.Inventario.Escrito(ctx, e, "softwareSO", "softwareVersion", "serie")
	if err != nil {
		return nil, err
	}
	por := func(k string) *api.EscritoPor {
		if y, hay := escrito[k]; hay {
			return &api.EscritoPor{Quien: y.Quien, Cuando: y.Cuando}
		}
		return nil
	}
	r.Escrito.So, r.Escrito.Version = por("softwareSO"), por("softwareVersion")
	if admin {
		r.Escrito.Serie = por("serie")
	}
	if x == nil {
		return r, nil
	}
	l := slices.DeleteFunc(slices.Clone(x.Cambios), func(c versiones.Cambio) bool { return c.Campo == "serie" && !admin })
	if int(min(n, int64(len(l)))) > 0 {
		l = l[min(int(n), len(l)):]
	}
	const pagina = 50
	for i, c := range l {
		if i == pagina {
			t := strconv.FormatInt(n+pagina, 10)
			r.Siguiente = &t
			break
		}
		r.Datos = append(r.Datos, api.CambioVersion{Id: uid(c.ID), Equipo: uid(e.ID), Campo: api.CambioVersionCampo(c.Campo), Antes: c.Antes, Despues: c.Despues, Cuando: c.Cuando, Hasta: c.Hasta, Fuente: api.FuenteVersion(c.Fuente)})
	}
	return r, nil
}

// Casar una lectura con su equipo: por la MAC que tiene esa dirección ahora (ARP o Wi-Fi) si se sabe; si no, por la dirección que debe tener.
// Con ninguno o con varios, de nadie. Lo leído antes del alta del equipo es de otro aparato (uno que reemplazó, con la misma IP).
func (s *Servidor) Casar(v lectura.Version) (string, bool) {
	ips := []string{v.IP}
	if v.IP == "" {
		ips = s.pi()
	}
	inv := s.Inventario.Foto()
	unico := func(l []*inventario.Equipo) *inventario.Equipo {
		l = slices.Compact(slices.DeleteFunc(l, func(e *inventario.Equipo) bool { return e == nil || e.Etapa != inventario.EnUso }))
		if len(l) != 1 {
			return nil
		}
		return l[0]
	}
	var porMAC, porIP []*inventario.Equipo
	ahora, _ := s.ipsAhora()
	for m, l := range ahora {
		if slices.ContainsFunc(l, func(x string) bool { return slices.Contains(ips, x) }) {
			porMAC = append(porMAC, inv.DeMAC(m))
		}
	}
	for _, e := range inv.Vigentes() {
		if slices.Contains(ips, s.Vivo.IPDe(e)) {
			porIP = append(porIP, e)
		}
	}
	slices.SortFunc(porMAC, func(a, b *inventario.Equipo) int { return strings.Compare(id(a), id(b)) })
	e := unico(porMAC)
	if len(porMAC) == 0 {
		e = unico(porIP)
	}
	if e == nil {
		return "", false
	}
	if alta, err := s.Inventario.Alta(context.Background(), e.ID); err != nil || v.Leido.Before(alta) {
		return "", false
	}
	return e.ID, true
}

func id(e *inventario.Equipo) string {
	if e == nil {
		return ""
	}
	return e.ID
}

// EnLinea el nombre de un equipo y cómo se llama en la línea de tiempo.
func (s *Servidor) EnLinea(id string) (nombre, equipo string) {
	e := s.Inventario.Foto().Equipo(id)
	if e == nil {
		return "", ""
	}
	switch e.Tipo {
	case "switch":
		return e.Nombre, "switch"
	case "controlador":
		return e.Nombre, "ewc"
	}
	return e.Nombre, "otro"
}
