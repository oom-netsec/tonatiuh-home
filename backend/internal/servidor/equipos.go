package servidor

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/bambu"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/informes"
	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/modulos/casa"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/sesiones"
	"tonatiuh/backend/internal/textos"
)

const diasPorAprobar = 30

func (s *Servidor) ListarEquipos(ctx context.Context, q api.ListarEquiposRequestObject) (api.ListarEquiposResponseObject, error) {
	n, err := cursor(q.Params.Cursor)
	if err != nil {
		return nil, err
	}
	limite, busca := o(q.Params.Limite, 100), strings.ToLower(strings.TrimSpace(o(q.Params.Q, "")))
	rol := de(ctx).ses.Rol
	var l []*inventario.Equipo
	for _, e := range s.Inventario.Foto().Equipos {
		if (q.Params.Tipo != nil && e.Tipo != *q.Params.Tipo) || (q.Params.Etapa != nil && e.Etapa != *q.Params.Etapa) || (q.Params.Etapa == nil && e.Etapa == inventario.Retirado) {
			continue // los retirados salen solo si se piden
		}
		if busca != "" && !strings.Contains(strings.ToLower(e.Nombre+" "+e.Modelo+" "+e.Dueno+" "+strings.Join(e.MACs(), " ")+" "+s.Vivo.IPDe(e)+s.deFicha(e, rol)), busca) {
			continue
		}
		if q.Params.Etiqueta != nil && (rol == sesiones.Pared || !llevaTodas(e, *q.Params.Etiqueta)) {
			continue
		}
		l = append(l, e)
	}
	r := api.ListarEquipos200JSONResponse{Datos: []api.Equipo{}}
	for i := int(min(n, int64(len(l)))); i < len(l) && len(r.Datos) < limite; i++ {
		r.Datos = append(r.Datos, s.equipo(ctx, l[i]))
	}
	if fin := int(n) + len(r.Datos); fin < len(l) && len(r.Datos) > 0 {
		c := strconv.Itoa(fin)
		r.Siguiente = &c
	}
	return r, nil
}

func (s *Servidor) hallar(id string) (*inventario.Equipo, error) {
	if e := s.Inventario.Foto().Equipo(id); e != nil {
		return e, nil
	}
	return nil, fallo.NoExiste("Ese equipo no existe").T("error.equipo.no_existe")
}

func (s *Servidor) Equipo(ctx context.Context, q api.EquipoRequestObject) (api.EquipoResponseObject, error) {
	e, err := s.hallar(q.Equipo)
	if err != nil {
		return nil, err
	}
	return api.Equipo200JSONResponse(s.equipo(ctx, e)), nil
}

func (s *Servidor) CrearEquipo(ctx context.Context, q api.CrearEquipoRequestObject) (api.CrearEquipoResponseObject, error) {
	e, err := s.Inventario.Crear(ctx, s.actor(ctx), nuevo(*q.Body, s.interfaces(ctx, "interfaces")))
	if err != nil {
		return nil, err
	}
	return api.CrearEquipo201JSONResponse(s.equipo(ctx, e)), nil
}

func (s *Servidor) EditarEquipo(ctx context.Context, q api.EditarEquipoRequestObject) (api.EditarEquipoResponseObject, error) {
	var n *inventario.Nuevo
	if q.Body.Cambios != nil {
		x := nuevo(*q.Body.Cambios, s.interfaces(ctx, "cambios", "interfaces"))
		n = &x
	}
	if q.Params.XPin != nil { // 1.16: con PIN bueno, cambiar IP, MAC o flujo no quita la contraseña de video; uno malo no cambia nada
		p := de(ctx)
		if err := s.Acciones.PIN(ctx, *q.Params.XPin, p.ses.Usuario, p.ip, "editarEquipo", "/equipos/"+q.Equipo); err != nil {
			return nil, err
		}
		if n != nil {
			n.ConservarSecreto = true
		}
	}
	e, err := s.Inventario.Editar(ctx, s.actor(ctx), q.Equipo, q.Body.Revision, n)
	if err != nil {
		if f := fallo.De(err); f != nil && f.Codigo == "revision" { // para que se vea la diferencia
			if x := s.Inventario.Foto().Equipo(q.Equipo); x != nil {
				return nil, f.Con(map[string]any{"actual": s.equipo(ctx, x)})
			}
		}
		return nil, err
	}
	return api.EditarEquipo200JSONResponse(s.equipo(ctx, e)), nil
}

func (s *Servidor) BorrarEquipo(ctx context.Context, q api.BorrarEquipoRequestObject) (api.BorrarEquipoResponseObject, error) {
	if err := s.Inventario.Borrar(ctx, s.actor(ctx), q.Equipo, q.Params.Confirmo); err != nil {
		return nil, err
	}
	return api.BorrarEquipo204Response{}, s.Vivo.Olvidar()
}

func (s *Servidor) RetirarEquipo(ctx context.Context, q api.RetirarEquipoRequestObject) (api.RetirarEquipoResponseObject, error) {
	e, err := s.Inventario.Retirar(ctx, s.actor(ctx), q.Equipo)
	if err != nil {
		return nil, err
	}
	return api.RetirarEquipo200JSONResponse(s.equipo(ctx, e)), nil
}

func (s *Servidor) ReactivarEquipo(ctx context.Context, q api.ReactivarEquipoRequestObject) (api.ReactivarEquipoResponseObject, error) {
	e, err := s.Inventario.Reactivar(ctx, s.actor(ctx), q.Equipo)
	if err != nil {
		return nil, err
	}
	return api.ReactivarEquipo200JSONResponse(s.equipo(ctx, e)), nil
}

func (s *Servidor) MoverEquipo(ctx context.Context, q api.MoverEquipoRequestObject) (api.MoverEquipoResponseObject, error) {
	e, err := s.Inventario.Mover(ctx, s.actor(ctx), q.Equipo, *deLugar(q.Body))
	if err != nil {
		return nil, err
	}
	return api.MoverEquipo200JSONResponse(s.equipo(ctx, e)), nil
}

func (s *Servidor) QuitarLugar(ctx context.Context, q api.QuitarLugarRequestObject) (api.QuitarLugarResponseObject, error) {
	e, err := s.Inventario.QuitarLugar(ctx, s.actor(ctx), q.Equipo)
	if err != nil {
		return nil, err
	}
	return api.QuitarLugar200JSONResponse(s.equipo(ctx, e)), nil
}

func (s *Servidor) PonerSecreto(ctx context.Context, q api.PonerSecretoRequestObject) (api.PonerSecretoResponseObject, error) {
	e, err := s.hallar(q.Equipo)
	if err != nil {
		return nil, err
	}
	if len(e.Flujos) == 0 {
		return nil, fallo.Conflicto("sin_video", "Ese equipo no tiene video").T("error.equipo.sin_video")
	}
	if q.Body.Usuario == "" || q.Body.Contrasena == "" || len(q.Body.Usuario) > 64 || len(q.Body.Contrasena) > 128 {
		return nil, fallo.Invalido("secreto", "Usuario hasta 64 y contraseña hasta 128 caracteres").T("error.equipo.secreto")
	}
	if err := s.Recolector.Pedir(ctx, "PUT", "/camaras/"+e.ID+"/secreto", casa.Credencial{Usuario: q.Body.Usuario, Contrasena: q.Body.Contrasena}, nil); err != nil {
		return nil, sinRecolector(err)
	}
	return api.PonerSecreto204Response{}, s.Inventario.PonerSecreto(ctx, s.actor(ctx), e.ID)
}

func sinRecolector(err error) error {
	if f := fallo.De(err); f == nil || strings.HasPrefix(f.Codigo, "firma") {
		return fallo.NoDisponible("recolector", "El recolector no contesta").T("error.recolector.no_contesta")
	}
	return err
}

func revision(r inventario.Revision, rol string) (api.Revision, error) {
	x := api.Revision{Id: uid(r.ID), Cuando: r.Cuando, Quien: r.Quien, Objeto: r.Objeto, ObjetoId: r.ObjetoID, Resumen: r.Resumen, Deshecha: r.Deshecha}
	for _, p := range []struct {
		de *string
		a  **map[string]any
	}{{r.Antes, &x.Antes}, {r.Despues, &x.Despues}} {
		if p.de != nil {
			m := map[string]any{}
			if err := json.Unmarshal([]byte(*p.de), &m); err != nil {
				return x, err
			}
			sinReserva(m, rol)
			*p.a = &m
		}
	}
	return x, nil
}

func (s *Servidor) Revisiones(ctx context.Context, q api.RevisionesRequestObject) (api.RevisionesResponseObject, error) {
	n, err := cursor(q.Params.Cursor)
	if err != nil {
		return nil, err
	}
	limite := o(q.Params.Limite, 100)
	l, err := s.Inventario.Revisiones(ctx, "equipo", q.Equipo, n, limite+1)
	if err != nil {
		return nil, err
	}
	if len(l) == 0 && n == 0 { // un equipo borrado conserva las suyas
		return nil, fallo.NoExiste("Ese equipo no existe").T("error.equipo.no_existe")
	}
	r := api.Revisiones200JSONResponse{Datos: []api.Revision{}}
	for i, x := range l {
		if i == limite {
			c := strconv.FormatInt(l[i-1].N, 10)
			r.Siguiente = &c
			break
		}
		y, err := revision(x, de(ctx).ses.Rol)
		if err != nil {
			return nil, err
		}
		r.Datos = append(r.Datos, y)
	}
	return r, nil
}

func (s *Servidor) Deshacer(ctx context.Context, q api.DeshacerRequestObject) (api.DeshacerResponseObject, error) {
	r, err := s.Inventario.Deshacer(ctx, s.actor(ctx), q.Revision)
	if err != nil {
		return nil, err
	}
	x, err := revision(r, de(ctx).ses.Rol)
	return api.Deshacer200JSONResponse(x), err
}

// ── por aprobar y reemplazo ─────────────────────────────────────────────────

// porAprobar: MAC vistas en 30 días que no son de ningún equipo vigente.
func (s *Servidor) porAprobar() []series.Visto {
	inv, corte := s.Inventario.Foto(), s.c.Ahora().Unix()-diasPorAprobar*series.Dia
	r := []series.Visto{}
	for m, v := range s.Series.Vistos() {
		if v.Ultima >= corte && inv.DeMAC(m) == nil {
			r = append(r, v)
		}
	}
	slices.SortFunc(r, func(a, b series.Visto) int { return cmp.Or(cmp.Compare(b.Ultima, a.Ultima), cmp.Compare(a.MAC, b.MAC)) })
	return r
}

// macCambiadas: una MAC privada sin equipo, en la IP fija de uno que ya no se ve con la suya, es ese equipo con MAC nueva. Se ofrece; no se aplica sola.
func (s *Servidor) macCambiadas() map[string]*inventario.Equipo {
	r, inv, vistos := map[string]*inventario.Equipo{}, s.Inventario.Foto(), s.Series.Vistos()
	for _, v := range s.porAprobar() {
		if !lectura.MACPrivada(v.MAC) || v.IP == "" {
			continue
		}
		for _, e := range inv.Vigentes() {
			if e.IPFija() == v.IP && !slices.ContainsFunc(e.MACs(), func(m string) bool { return vistos[m].Ultima > v.Ultima-diezMin }) {
				r[v.MAC] = e
			}
		}
	}
	return r
}

const diezMin = 600

// direccionesRaras para Salud: en otra IP que la suya, o con otra MAC.
func (s *Servidor) direccionesRaras() (l []informes.Hallazgo) {
	f := s.Vivo.Foto()
	for _, e := range s.Inventario.Foto().Vigentes() {
		if ip, debe := f.OtraIP(e); ip != "" {
			l = append(l, informes.Hallazgo{Nivel: "revisar", Regla: "ip_distinta", Objeto: e.Nombre, Equipo: &e.ID, Que: "Se ve en otra IP: " + ip + "; debe tener " + debe, Revisar: "La reserva del módem o la IP puesta en el equipo. Se sigue vigilando la que debe tener",
				Textos: textos.Textos{"que": textos.T("hallazgo.ip_distinta.que", "ip", ip, "debe", debe), "revisar": textos.T("hallazgo.ip_distinta.revisar")}})
		}
	}
	m := s.macCambiadas()
	for _, k := range slices.Sorted(maps.Keys(m)) {
		l = append(l, informes.Hallazgo{Nivel: "revisar", Regla: "mac_cambiada", Objeto: m[k].Nombre, Equipo: &m[k].ID, Que: "Parece que cambió de MAC: " + k + " (privada) usa su IP " + m[k].IPFija(), Revisar: "Si es el mismo aparato, pon esa MAC en su ficha o desactiva la MAC privada en él",
			Textos: textos.Textos{"que": textos.T("hallazgo.mac_cambiada.que", "mac", k, "ip", m[k].IPFija()), "revisar": textos.T("hallazgo.mac_cambiada.revisar")}})
	}
	return l
}

func (s *Servidor) PorAprobar(context.Context, api.PorAprobarRequestObject) (api.PorAprobarResponseObject, error) {
	if s.nadaLeido() {
		return nil, sinDatos("de la red", "error.sin_datos.red")
	}
	r := api.PorAprobar200JSONResponse{}
	cambiadas := s.macCambiadas()
	for _, v := range s.porAprobar() {
		r = append(r, api.PorAprobar{Mac: v.MAC, MacPrivada: lectura.MACPrivada(v.MAC), Fabricante: s.OUI.Fabricante(v.MAC), Ip: texto(v.IP), Donde: s.dondeCrudo(v.MAC, v.Donde, v.Ultima), Primera: fecha(v.Primera), Ultima: fecha(v.Ultima), MacCambiadaDe: idEquipo(cambiadas[v.MAC]), Textos: enAPI(s.dondeT(s.dondeCrudo(v.MAC, v.Donde, v.Ultima)))})
	}
	return r, nil
}

func (s *Servidor) visto(mac string) (inventario.Visto, bool) {
	v, hay := s.Series.Vistos()[mac]
	return inventario.Visto{MAC: mac, IP: v.IP, Donde: v.Donde, Fabricante: s.OUI.Fabricante(mac)}, hay
}

func (s *Servidor) Aprobar(ctx context.Context, q api.AprobarRequestObject) (api.AprobarResponseObject, error) {
	return api.Aprobar204Response{}, s.Inventario.Aprobar(ctx, s.actor(ctx), q.Body.Macs, s.visto)
}

// AprobarTodos (0.1): lo pendiente, de maxAprobar en maxAprobar, cada uno con su nombre sugerido.
func (s *Servidor) AprobarTodos(ctx context.Context, _ api.AprobarTodosRequestObject) (api.AprobarTodosResponseObject, error) {
	var macs []string
	for _, v := range s.porAprobar() {
		macs = append(macs, v.MAC)
	}
	sugerido := func(m string) (inventario.Visto, bool) {
		v, hay := s.visto(m)
		v.Nombre = s.nombreSugerido(m)
		return v, hay
	}
	n := 0
	for l := range slices.Chunk(macs, inventario.MaxAprobar) {
		if err := s.Inventario.Aprobar(ctx, s.actor(ctx), l, sugerido); err != nil {
			return nil, err
		}
		n += len(l)
	}
	return api.AprobarTodos200JSONResponse{Aprobados: n}, nil
}

func (s *Servidor) PlanReemplazo(_ context.Context, q api.PlanReemplazoRequestObject) (api.PlanReemplazoResponseObject, error) {
	f := s.Inventario.Foto()
	e, _, err := f.PuedeReemplazar(q.Params.Viejo, q.Params.Mac)
	if err != nil {
		return nil, err
	}
	n, hay := s.visto(q.Params.Mac)
	if !hay {
		return nil, fallo.Invalido("mac", "%s no se ha visto en la red", q.Params.Mac).T("error.equipo.no_visto", "mac", q.Params.Mac)
	}
	p := api.Plan{Nombre: e.Nombre, Hereda: []string{"nombre", "tipo", "notas", "vigilancia"}, Pasos: []string{}}
	tt := textos.Textos{"hereda.0": textos.T("plan.hereda.nombre"), "hereda.1": textos.T("plan.hereda.tipo"), "hereda.2": textos.T("plan.hereda.notas"), "hereda.3": textos.T("plan.hereda.vigilancia")}
	hereda := func(si bool, t string, x textos.Texto) {
		if si {
			tt["hereda."+strconv.Itoa(len(p.Hereda))] = x
			p.Hereda = append(p.Hereda, t)
		}
	}
	paso := func(si bool, t string, x textos.Texto) {
		if si {
			tt["pasos."+strconv.Itoa(len(p.Pasos))] = x
			p.Pasos = append(p.Pasos, t)
		}
	}
	if ip := s.Vivo.IPDe(e); ip != "" && !strings.HasPrefix(ip, "169.254.") { // esa se la inventa el equipo cuando no hay DHCP
		paso(true, "Si "+ip+" está reservada en el módem, cambia la reserva a la MAC "+n.MAC+"; si es fija en el equipo, ponla en el nuevo.", textos.T("plan.paso.ip", "ip", ip, "mac", n.MAC))
	}
	vs := s.Series.Vistos()
	for _, m := range e.MACs() {
		if v, hay := s.visto(m); hay && v.Donde != n.Donde {
			va, nd := s.dondeCrudo(m, v.Donde, vs[m].Ultima), s.dondeCrudo(n.MAC, n.Donde, vs[n.MAC].Ultima)
			a, z := s.dondeT(va)["donde"], s.dondeT(nd)["donde"]
			if t := "El anterior estaba en " + va + " y el nuevo está en " + nd + ": revisa que sea el lugar correcto."; a.Clave != "" && z.Clave != "" {
				paso(true, t, textos.T("plan.paso.lugar_distinto", "antes", a, "ahora", z))
			} else {
				p.Pasos = append(p.Pasos, t)
			}
			break
		}
	}
	hereda(e.Lugar != nil, "lugar en el plano", textos.T("plan.hereda.lugar"))
	paso(e.Lugar != nil, "Hereda su lugar en el plano: que quede instalado en el mismo sitio.", textos.T("plan.paso.lugar"))
	hereda(e.RolRed.Presencia, "presencia", textos.T("plan.hereda.presencia"))
	hereda(len(e.Flujos) > 0, "video", textos.T("plan.hereda.video"))
	paso(len(e.Flujos) > 0, "Vuelve a poner la contraseña de la cámara: la anterior era del otro aparato.", textos.T("plan.paso.video"))
	hereda(slices.ContainsFunc(f.Enlaces, func(x inventario.Enlace) bool { return x.A.Equipo == e.ID || x.B.Equipo == e.ID }), "enlaces y sitio en el diagrama", textos.T("plan.hereda.enlaces"))
	paso(lectura.MACPrivada(n.MAC), "El nuevo usa MAC privada: desactívala en el equipo o su nombre se perderá cuando cambie.", textos.T("plan.paso.mac_privada"))
	p.Textos = enAPI(tt)
	return api.PlanReemplazo200JSONResponse(p), nil
}

func (s *Servidor) Reemplazar(ctx context.Context, q api.ReemplazarRequestObject) (api.ReemplazarResponseObject, error) {
	e, err := s.Inventario.Reemplazar(ctx, s.actor(ctx), q.Body.Viejo.String(), q.Body.Mac, s.visto)
	if err != nil {
		return nil, err
	}
	return api.Reemplazar200JSONResponse(s.equipo(ctx, e)), nil
}

func (s *Servidor) Catalogos(context.Context, api.CatalogosRequestObject) (api.CatalogosResponseObject, error) {
	return api.Catalogos200JSONResponse{Tipos: inventario.Tipos, Iconos: inventario.Iconos}, nil
}

func (s *Servidor) Guias(_ context.Context, q api.GuiasRequestObject) (api.GuiasResponseObject, error) {
	return api.Guias200JSONResponse(s.guias[string(o(q.Params.Idioma, "es"))]), nil
}

// ── aparatos ────────────────────────────────────────────────────────────────

func (s *Servidor) deTipo(tipo, nombre, clave string) (*inventario.Equipo, error) {
	if e := s.Inventario.Foto().DeTipo(tipo); e != nil {
		return e, nil
	}
	return nil, fallo.NoExiste("No hay %s en el inventario", nombre).T(clave)
}

func (s *Servidor) Bambu(context.Context, api.BambuRequestObject) (api.BambuResponseObject, error) {
	r, err := s.BambuAhora()
	if err != nil {
		return nil, err
	}
	return api.Bambu200JSONResponse(r), nil
}

// bambu: el equipo y lo último leído. EnLinea exige además que la fuente siga viva.
func (s *Servidor) bambu() (e *inventario.Equipo, d lectura.DatosBambu, rechazada bool, err error) {
	if e, err = s.deTipo("impresora3d", "impresora 3D", "error.equipo.no_hay_impresora3d"); err != nil {
		return nil, d, false, err
	}
	for _, f := range s.Vivo.Fuentes() {
		if f.ID == lectura.Bambu {
			rechazada = f.Error != nil && *f.Error == bambu.ErrRechazada.Error()
			if x := s.Vivo.Foto().Bambu; x != nil {
				d = *x
				d.EnLinea = d.EnLinea && f.Estado != "caido" && !rechazada
				return e, d, rechazada, nil
			}
		}
	}
	if rechazada {
		return nil, d, true, fallo.NoDisponible("sin_datos", "%v", bambu.ErrRechazada).T("error.bambu.rechazada")
	}
	return nil, d, false, sinDatos("de la impresora 3D", "error.sin_datos.impresora3d")
}

// BambuAhora en la forma del contrato (también sale por el flujo en vivo).
func (s *Servidor) BambuAhora() (api.Bambu, error) {
	e, d, rechazada, err := s.bambu()
	if err != nil {
		return api.Bambu{}, err
	}
	errores := d.Errores
	if rechazada {
		errores = append([]string{bambu.ErrRechazada.Error()}, errores...)
	}
	var portada *string
	if d.Portada {
		x := "/api/v1/equipos/bambu/portada"
		portada = &x
	}
	return pasar[api.Bambu](map[string]any{"equipo": e.ID, "enLinea": d.EnLinea, "estado": d.Estado, "avance": d.Avance, "capa": d.Capa, "capas": d.Capas, "restanteS": d.RestanteS, "termina": d.Termina,
		"tarea": d.Tarea, "portada": portada, "camara": nil, "boquilla": d.Boquilla, "cama": d.Cama, "luz": d.Luz, "ams": d.AMS, "humedadAms": d.HumedadAMS, "errores": errores, "leido": d.Leido})
}

func (s *Servidor) PortadaBambu(ctx context.Context, _ api.PortadaBambuRequestObject) (api.PortadaBambuResponseObject, error) {
	_, d, _, err := s.bambu()
	if err != nil {
		return nil, err
	}
	if !d.Portada {
		return nil, fallo.NoExiste("Lo que imprime no tiene portada").T("error.bambu.sin_portada")
	}
	ctx, fin := context.WithTimeout(ctx, 30*time.Second)
	defer fin()
	var img []byte
	if err := s.Recolector.Pedir(ctx, "GET", "/bambu/portada", nil, &img); err != nil {
		return nil, sinRecolector(err)
	}
	return api.PortadaBambu200ImagepngResponse{Body: bytes.NewReader(img), ContentLength: int64(len(img))}, nil
}

// LuzBambu va por el ejecutor, como todo cambio; sin PIN (§7), solo admin.
func (s *Servidor) LuzBambu(ctx context.Context, q api.LuzBambuRequestObject) (api.LuzBambuResponseObject, error) {
	e, d, _, err := s.bambu()
	if err != nil {
		return nil, err
	}
	if !d.EnLinea {
		return nil, fallo.Conflicto("desconectada", "La impresora 3D está desconectada").T("error.bambu.desconectada")
	}
	p := de(ctx)
	return api.LuzBambu204Response{}, s.Acciones.Luz(ctx, q.Body.Encendida, d.Luz, p.ses.Usuario, p.ip, e.ID, e.Nombre)
}

func (s *Servidor) Impresora(context.Context, api.ImpresoraRequestObject) (api.ImpresoraResponseObject, error) {
	e, err := s.deTipo("impresora", "impresora", "error.equipo.no_hay_impresora")
	if err != nil {
		return nil, err
	}
	d := s.Vivo.Foto().Impresora
	if d == nil {
		return nil, sinDatos("de la impresora", "error.sin_datos.impresora")
	}
	// en línea = contesta; detenida o sin papel es otra cosa (eso va en su estado)
	fuentes := map[string]string{}
	for _, f := range s.Vivo.Fuentes() {
		fuentes[f.ID] = f.Estado
	}
	enLinea := fuentes[lectura.Impresora] == "ok"
	if x, hay := s.Vivo.Foto().Sondas[e.ID]; hay && fuentes[lectura.Sondas] != "caido" {
		enLinea = x.OK
	}
	return pasar[api.Impresora200JSONResponse](map[string]any{"equipo": e.ID, "estado": d.Estado, "enLinea": enLinea, "tintas": d.Tintas})
}

func (s *Servidor) Computadoras(context.Context, api.ComputadorasRequestObject) (api.ComputadorasResponseObject, error) {
	r, f := api.Computadoras200JSONResponse{}, s.Vivo.Foto()
	for _, e := range s.Inventario.Foto().Vigentes() {
		_, conAgente := f.Agentes[e.ID]
		if !conAgente && e.Regla() != "computadora" && (e.RolRed.Regla != nil || e.Tipo != "computadora") { // el alta de la interfaz no pone regla
			continue
		}
		x := api.Computadora{Equipo: uid(e.ID)}
		if d, hay := f.PC(e); hay {
			x.Cpu, x.Ram, x.Disco, x.EncendidoH, x.Ssh, x.Leido = f32(d.CPU), f32(d.RAM), f32(d.Disco), f32(d.EncendidoH), d.SSH, noCero(d.Leido)
			discos := make([]struct {
				Nombre string   `json:"nombre"`
				Pct    *float32 `json:"pct"`
			}, len(d.Discos))
			for i, y := range d.Discos {
				discos[i].Nombre, discos[i].Pct = y.Nombre, f32(y.Pct)
			}
			x.Discos = &discos
		}
		if d, hay := f.Agente(e); hay { // lo del agente va sobre lo de laptop-1
			x.Cpu, x.Ram, x.EncendidoH, x.Leido, x.Parches, x.ParchesRevisado = f32(d.CPU), f32(d.RAM), f32(d.EncendidoH), noCero(d.Leido), d.Parches, d.ParchesRevisado
			if d.SO != "" {
				x.So = &d.SO
			}
			discos := make([]struct {
				Nombre string   `json:"nombre"`
				Pct    *float32 `json:"pct"`
			}, len(d.Discos))
			for i, y := range d.Discos {
				discos[i].Nombre, discos[i].Pct = y.Nombre, f32(y.Pct)
			}
			x.Discos = &discos
			var servicios []struct {
				Activo bool   `json:"activo"`
				Nombre string `json:"nombre"`
			}
			for _, y := range d.Servicios {
				if slices.Contains(e.Ficha.Servicios, y.Nombre) {
					servicios = append(servicios, struct {
						Activo bool   `json:"activo"`
						Nombre string `json:"nombre"`
					}{y.Activo, y.Nombre})
				}
			}
			if d.Servicios != nil {
				x.Servicios = &servicios
			}
		}
		r = append(r, x)
	}
	return r, nil // una que no ha reportado va con todo nulo: `leido` nulo es «sin reportar»
}

// RouterEstudio: sus clientes son las MAC que el switch aprendió por su puerto, sin contarlo a él (la Pi y la laptop incluidas).
func (s *Servidor) RouterEstudio(context.Context, api.RouterEstudioRequestObject) (api.RouterEstudioResponseObject, error) {
	e, err := s.deTipo("router", "router", "error.equipo.no_hay_router")
	if err != nil {
		return nil, err
	}
	if s.Vivo.Foto().Switch == nil {
		return nil, sinDatos("del switch", "error.sin_datos.switch")
	}
	estado, _ := s.Vivo.Estado(e.ID)
	r := api.RouterEstudio200JSONResponse{Equipo: uid(e.ID), EnLinea: estado == "ok" || estado == "aviso"}
	suyas := e.MACs()
	for _, p := range s.Vivo.Foto().Puertos() {
		n, es := 0, false
		for _, m := range p.MACs {
			if slices.Contains(suyas, m.MAC) {
				es = true
			} else {
				n++
			}
		}
		if es {
			r.Clientes = &n
		}
	}
	return r, nil
}

// historia de unas MAC en la forma del contrato. Vacía, con primera y última nulas, si nunca se han visto.
func (s *Servidor) historia(ctx context.Context, macs []string, dias *int) (api.Expediente, error) {
	r := api.Expediente{Dias: o(dias, 7)}
	x, err := s.informe().Expediente(ctx, macs, r.Dias)
	if err != nil {
		return r, err
	}
	if x == nil {
		x = &informes.Expediente{PorAP: map[string]int{}, PorBanda: map[string]int{}, SSIDs: []string{}, IPs: []string{}, Puertos: []string{}}
	} else {
		r.Primera, r.Ultima = fechaP(&x.Primera), fechaP(&x.Ultima)
	}
	r.Minutos, r.PorAp, r.PorBanda, r.Ssids = x.Minutos, x.PorAP, x.PorBanda, x.SSIDs
	r.PorHora, r.Saltos, r.Salidas, r.Ips, r.Puertos = x.PorHora[:], x.Saltos, x.Salidas, x.IPs, x.Puertos
	if v := x.Senal; v != nil {
		r.Senal = &struct {
			Max  float32 `json:"max"`
			Min  float32 `json:"min"`
			Prom float32 `json:"prom"`
		}{float32(v.Max), float32(v.Min), float32(v.Prom)}
	}
	return r, nil
}

func (s *Servidor) Expediente(ctx context.Context, q api.ExpedienteRequestObject) (api.ExpedienteResponseObject, error) {
	e, err := s.hallar(q.Equipo)
	if err != nil {
		return nil, err
	}
	r, err := s.historia(ctx, e.MACs(), q.Params.Dias)
	r.Equipo = uid(e.ID)
	return api.Expediente200JSONResponse(r), err
}

func (s *Servidor) ExpedienteMac(ctx context.Context, q api.ExpedienteMacRequestObject) (api.ExpedienteMacResponseObject, error) {
	r, err := s.historia(ctx, []string{q.Mac}, q.Params.Dias)
	if err == nil && r.Primera == nil {
		err = fallo.NoExiste("Eso nunca se ha visto en la red").T("error.equipo.nunca_visto")
	}
	if err != nil {
		return nil, err
	}
	return api.ExpedienteMac200JSONResponse{Mac: q.Mac, Dias: r.Dias, Primera: *r.Primera, Ultima: *r.Ultima, Minutos: r.Minutos, PorAp: r.PorAp, PorBanda: r.PorBanda, Ssids: r.Ssids, Senal: r.Senal,
		PorHora: r.PorHora, Saltos: r.Saltos, Salidas: r.Salidas, Ips: r.Ips, Puertos: r.Puertos}, nil
}
