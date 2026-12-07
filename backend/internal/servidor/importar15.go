package servidor

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/getkin/kin-openapi/openapi3"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/auditoria"
	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/programadas"
	"tonatiuh/backend/internal/textos"
)

// Exportar e importar lo que escribió el dueño.

const (
	formatoHoy   = 1  // el de Exportacion; cada uno nuevo trae su conversión desde el anterior
	guardarAntes = 10 // antes-*.json que se quedan
)

var topeArchivo = 8 << 20 // lo que acepta importar; exportar no da más (variable: las pruebas lo bajan)

// ── exportar ────────────────────────────────────────────────────────────────

func (s *Servidor) exportacion(ctx context.Context, f *inventario.Foto, sils []auditoria.Silenciado, progs []programadas.Programada) (api.Exportacion, error) {
	var x api.Exportacion
	x.Formato, x.Exportado, x.Quien = formatoHoy, s.c.Ahora().UTC(), de(ctx).ses.Usuario
	x.Tonatiuh.Version, x.Tonatiuh.Commit, x.Tonatiuh.Contrato = s.c.Version, s.c.Commit, versionContrato
	d := f.Datos()
	x.Datos.Red.Prefijo, x.Datos.Red.DhcpDesde, x.Datos.Red.Hasta = d.Red.Prefijo, d.Red.DHCPDesde, d.Red.Hasta
	x.Datos.Equipos, x.Datos.Enlaces, x.Datos.Programadas, x.Datos.Silencios = []api.Equipo{}, []api.Enlace{}, []api.Programada{}, []api.SilencioExportado{}
	for _, e := range d.Equipos {
		x.Datos.Equipos = append(x.Datos.Equipos, s.equipo(ctx, e))
	}
	for _, e := range d.Enlaces {
		x.Datos.Enlaces = append(x.Datos.Enlaces, enlace(enlaceVivo{Enlace: e}))
	}
	var err error
	nodos := d.Diagrama.Nodos // todos: los retirados guardan su sitio
	if nodos == nil {
		nodos = []inventario.Nodo{}
	}
	if x.Datos.Diagrama, err = pasar[api.Diagrama](map[string]any{"id": d.Diagrama.ID, "titulo": d.Diagrama.Titulo, "revision": d.Diagrama.Revision, "nodos": nodos,
		"grupos": cmpOr(d.Diagrama.Grupos), "enlaces": []string{}}); err != nil {
		return x, err
	}
	pisos := slices.Clone(d.Pisos)
	for i := range pisos { // el fondo es una imagen aparte y no viaja en el archivo
		// shortcut: PisoExportado (contrato) no tiene anchoCm ni fondoCm: no salen; cuando el contrato los tenga, que viajen
		pisos[i].Fondo, pisos[i].AnchoCm, pisos[i].FondoCm = nil, nil, nil
	}
	if x.Datos.Pisos, err = pasar[[]api.PisoExportado](pisos); err != nil {
		return x, err
	}
	for _, p := range progs {
		if p.Activa || p.PorConfirmar {
			r, err := s.Programada(p)
			if err != nil {
				return x, err
			}
			x.Datos.Programadas = append(x.Datos.Programadas, r)
		}
	}
	for _, m := range sils {
		h := m.Huella
		x.Datos.Silencios = append(x.Datos.Silencios, api.SilencioExportado{Equipo: m.Equipo, Hallazgo: m.Hallazgo, Motivo: m.Motivo, Quien: m.Quien, Desde: m.Cuando, Huella: &h})
	}
	return x, nil
}

func cmpOr[T any](l []T) []T {
	if l == nil {
		return []T{}
	}
	return l
}

type descarga struct {
	datos  []byte
	nombre string
}

func (d descarga) VisitExportarResponse(w http.ResponseWriter) error {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="`+d.nombre+`"`)
	w.WriteHeader(200)
	_, err := w.Write(d.datos)
	return err
}

func (s *Servidor) Exportar(ctx context.Context, _ api.ExportarRequestObject) (api.ExportarResponseObject, error) {
	sils, err := s.Silencios.Todos(ctx, nil)
	if err != nil {
		return nil, err
	}
	progs, err := s.Agenda.Lista(ctx)
	if err != nil {
		return nil, err
	}
	f := s.Inventario.Foto()
	x, err := s.exportacion(ctx, f, sils, progs)
	if err != nil {
		return nil, err
	}
	j, err := json.Marshal(x)
	if err != nil {
		return nil, err
	}
	if len(j) > topeArchivo { // uno que no se puede volver a meter no sale
		return nil, fallo.Conflicto("grande", "Lo exportado pasa de %d MB y no se podría volver a importar", topeArchivo>>20).T("error.exportar.grande", "mb", topeArchivo>>20)
	}
	p := de(ctx)
	if err := s.Libro.Asentar(ctx, bitacora.Asiento{Quien: p.ses.Usuario, Desde: p.ip, Que: "exportar", OK: true, Detalle: fmt.Sprintf("%d equipos", len(f.Equipos))}); err != nil {
		return nil, err
	}
	return descarga{j, "tonatiuh-" + x.Exportado.In(s.c.Zona).Format("2006-01-02") + ".json"}, nil
}

// ── leer un archivo ─────────────────────────────────────────────────────────

type equipoArchivo struct {
	inventario.Equipo
	ServiciosVigilados []string `json:"serviciosVigilados"`
}

type exportado struct {
	Formato  int `json:"formato"`
	Tonatiuh struct {
		Version  string `json:"version"`
		Contrato string `json:"contrato"`
	} `json:"tonatiuh"`
	Exportado time.Time `json:"exportado"`
	Quien     string    `json:"quien"`
	Datos     struct {
		Red         inventario.Red           `json:"red"`
		Equipos     []equipoArchivo          `json:"equipos"`
		Enlaces     []inventario.Enlace      `json:"enlaces"`
		Diagrama    inventario.Diagrama      `json:"diagrama"`
		Pisos       []inventario.Piso        `json:"pisos"`
		Programadas []programadas.Programada `json:"programadas"`
		Silencios   []api.SilencioExportado  `json:"silencios"`
	} `json:"datos"`
}

func (a exportado) inventario() inventario.Datos {
	d := inventario.Datos{Red: a.Datos.Red, Enlaces: a.Datos.Enlaces, Diagrama: a.Datos.Diagrama, Pisos: a.Datos.Pisos, Equipos: []*inventario.Equipo{}}
	for _, e := range a.Datos.Equipos {
		x := e.Equipo
		x.Servicios = e.ServiciosVigilados
		d.Equipos = append(d.Equipos, &x)
	}
	return d
}

var formaExportacion = sync.OnceValues(func() (*openapi3.Schema, error) {
	spec, err := api.GetSpec()
	if err != nil {
		return nil, err
	}
	return spec.Components.Schemas["Exportacion"].Value, nil
})

func noEsExportacion() error {
	return fallo.Invalido("formato", "No es un archivo exportado de Tonatiuh, o está dañado").T("error.importar.formato")
}

func archivoGrande() error {
	return fallo.Invalido("grande", "El archivo pasa de %d MB", topeArchivo>>20).T("error.importar.grande", "mb", topeArchivo>>20)
}

// leerArchivo: uno más nuevo se rechaza diciendo de cuál es; uno de este formato debe tener su forma entera.
func (s *Servidor) leerArchivo(crudo []byte) (a exportado, err error) {
	if len(crudo) > topeArchivo {
		return a, archivoGrande()
	}
	if json.Unmarshal(crudo, &a) != nil && a.Formato == 0 {
		return a, noEsExportacion()
	}
	if a.Formato > formatoHoy {
		return a, fallo.Conflicto("mas_nueva", "Es de Tonatiuh %s (formato %d), más nueva que esta (%s): pon esta al día antes de importarlo", a.Tonatiuh.Version, a.Formato, s.c.Version).
			T("error.importar.mas_nueva", "formato", a.Formato, "version", a.Tonatiuh.Version, "esta", s.c.Version)
	}
	forma, err := formaExportacion()
	if err != nil {
		return a, err
	}
	var v any
	if json.Unmarshal(crudo, &v) != nil || forma.VisitJSON(v) != nil {
		return a, noEsExportacion()
	}
	a = exportado{}
	if json.Unmarshal(crudo, &a) != nil {
		return a, noEsExportacion()
	}
	return a, nil
}

// ── simulacro y aplicación ──────────────────────────────────────────────────

type aplicacion struct {
	grande bool // lo de antes no se podría volver a importar
	huella string
	dados  map[string]time.Time // permisos que dio el ejecutor
	antes  string               // archivo con lo que había
}

type importacion struct {
	r             api.SimulacroImportacion
	entran, salen []programadas.Programada // las que reciben y pierden su permiso
	porConfirmar  []programadas.Programada // con aviso: entran sin permiso
	nProgramadas  int                      // cambios de programadas
	ponerSil      []auditoria.Silenciado
	quitarSil     []auditoria.Silenciado
	ponerProg     []programadas.Programada
	cancelarProg  []programadas.Programada
	totalCambios  [3]int
	plan          inventario.Plan
}

// palabra: un id de equipo o de hallazgo, sin espacios ni nada raro.
func palabra(t string) bool {
	return t != "" && len(t) <= 64 && !strings.ContainsFunc(t, func(r rune) bool { return r <= ' ' || r == 127 })
}

func cambioImportado(c inventario.Cambio) api.CambioImportado {
	r := api.CambioImportado{Objeto: api.CambioImportadoObjeto(c.Objeto), Id: c.ID, Nombre: c.Nombre, Campos: cmpOr(c.Campos), Mensaje: texto(c.Mensaje)}
	if c.Texto != nil {
		r.Textos = enAPI(textos.Textos{"mensaje": *c.Texto})
	}
	return r
}

func nombreProgramada(p programadas.Programada) string {
	n := p.Accion + " " + p.Puerto
	if p.Switch != "" {
		n += " en " + p.Switch
	}
	return n
}

// mismaProgramada: lo que hace y cuándo; lo demás es de su historia.
func mismaProgramada(a, b programadas.Programada) bool {
	return a.Switch == b.Switch && a.Accion == b.Accion && a.Puerto == b.Puerto && textoDe(a.Valor) == textoDe(b.Valor) && a.Cuando.Igual(b.Cuando)
}

func textoDe(t *string) string {
	if t == nil {
		return "\x00"
	}
	return *t
}

// importar compara el archivo con lo guardado, en una transacción; con ap, además lo aplica. Simulacro y aplicación pasan por aquí: misma huella.
func (s *Servidor) importar(ctx context.Context, a exportado, con bool, ap *aplicacion) (im importacion, err error) {
	p := de(ctx)
	datos := a.inventario()
	_, err = s.Inventario.Traer(ctx, s.actor(ctx), datos, ap != nil, func(tx base.Consultor, f *inventario.Foto, plan inventario.Plan) error {
		sils, err := s.Silencios.Todos(ctx, tx)
		if err != nil {
			return err
		}
		progs, err := s.Agenda.LeerEn(ctx, tx)
		if err != nil {
			return err
		}
		im = importacion{plan: plan}
		agrega, cambia, quita, conflictos := slices.Clone(plan.Agrega), slices.Clone(plan.Cambia), slices.Clone(plan.Quita), slices.Clone(plan.Conflictos)

		// silencios: por equipo y hallazgo
		nombre := func(equipo string) string {
			if e := f.Equipo(equipo); e != nil {
				return e.Nombre
			}
			return equipo
		}
		aqui := map[string]auditoria.Silenciado{}
		for _, x := range sils {
			aqui[x.Equipo+" "+x.Hallazgo] = x
		}
		vino, traidos := map[string]bool{}, map[string]bool{}
		for _, e := range datos.Equipos {
			traidos[e.ID] = true
		}
		for _, x := range a.Datos.Silencios {
			k := x.Equipo + " " + x.Hallazgo
			if vino[k] || !palabra(x.Equipo) || !palabra(x.Hallazgo) || strings.TrimSpace(x.Motivo) == "" {
				return noEsExportacion()
			}
			vino[k] = true
			// entra a nombre de quien importa, como si lo silenciara ahora
			n := auditoria.Silenciado{Equipo: x.Equipo, Hallazgo: x.Hallazgo, Silencio: auditoria.Silencio{Motivo: x.Motivo, Quien: p.ses.Usuario, Cuando: s.c.Ahora().UTC(), Huella: o(x.Huella, "")}}
			c := inventario.Cambio{Objeto: "silencio", ID: k, Nombre: x.Hallazgo + " · " + nombre(x.Equipo)}
			if x.Equipo != lectura.Switch && !traidos[x.Equipo] {
				c.Campos, c.Mensaje = []string{"equipo"}, "No hay equipo «"+x.Equipo+"» aquí"
				c.Texto = &textos.Texto{Clave: "importar.conflicto.equipo", Datos: map[string]any{"equipo": x.Equipo}}
				conflictos = append(conflictos, c)
				continue
			}
			h, hay := aqui[k]
			switch {
			case !hay:
				agrega = append(agrega, c)
			case h.Motivo != n.Motivo || h.Huella != n.Huella:
				for _, campo := range []struct {
					si   bool
					como string
				}{{h.Huella != n.Huella, "huella"}, {h.Motivo != n.Motivo, "motivo"}} {
					if campo.si {
						c.Campos = append(c.Campos, campo.como)
					}
				}
				cambia = append(cambia, c)
			default:
				continue
			}
			im.ponerSil = append(im.ponerSil, n)
		}
		for k, h := range aqui {
			if !vino[k] {
				quita = append(quita, inventario.Cambio{Objeto: "silencio", ID: k, Nombre: h.Hallazgo + " · " + nombre(h.Equipo)})
				im.quitarSil = append(im.quitarSil, h)
			}
		}

		// programadas: sin la bandera, ni las de aquí ni las del archivo
		activas := map[string]programadas.Programada{} // y las por confirmar: también están vigentes
		for _, x := range progs {
			if x.Activa || x.PorConfirmar {
				activas[x.ID] = x
			}
		}
		traidas := []programadas.Programada{}
		for _, x := range a.Datos.Programadas {
			if x.Activa || x.PorConfirmar {
				traidas = append(traidas, x)
			}
		}
		detalle := map[string]*api.ProgramadaImportada{}
		im.r.Programadas = len(traidas)
		var claves []programadas.Programada // lo que cuenta para la huella
		if con {
			for _, x := range progs {
				if x.Activa || x.PorConfirmar {
					claves = append(claves, programadas.Programada{ID: x.ID, Switch: x.Switch, Accion: x.Accion, Puerto: x.Puerto, Valor: x.Valor, Cuando: x.Cuando, PorConfirmar: x.PorConfirmar})
				}
			}
			ya := map[string]bool{}
			for _, x := range traidas {
				if ya[x.ID] {
					return noEsExportacion()
				}
				ya[x.ID] = true
				n := programadas.Programada{ID: x.ID, Switch: x.Switch, Accion: x.Accion, Puerto: x.Puerto, Valor: x.Valor, Cuando: x.Cuando, Zona: s.c.Zona.String(),
					Quien: p.ses.Usuario, Cuenta: p.ses.Cuenta(), Desde: p.ip, Activa: true, Corridas: []programadas.Corrida{}}
				c := inventario.Cambio{Objeto: "programada", ID: x.ID, Nombre: nombreProgramada(x)}
				campo, m, tx, aviso := s.programable(x)
				if tx != nil { // lo mismo que pide Programar
					c.Campos, c.Mensaje, c.Texto = []string{campo}, m, tx
					conflictos = append(conflictos, c)
					continue
				}
				n.PorConfirmar, n.Aviso, n.Activa = aviso != nil, aviso, aviso == nil // lo que Programar pediría confirmar, lo confirma el dueño
				d := &api.ProgramadaImportada{Switch: cmp.Or(x.Switch, principal), Accion: x.Accion, Puerto: x.Puerto, Valor: x.Valor, Zona: n.Zona, Aviso: aviso, Entra: api.Activa}
				if d.Cuando, err = pasar[api.Cuando](x.Cuando); err != nil {
					return err
				}
				if aviso != nil {
					d.Entra = api.PorConfirmar
				}
				detalle[x.ID] = d
				h, hay := activas[x.ID]
				if !(hay && h.Activa && mismaProgramada(h, n)) {
					claves = append(claves, programadas.Programada{ID: "traida " + x.ID, PorConfirmar: n.PorConfirmar}) // cómo entra, también en la huella
				}
				switch {
				case !hay:
					agrega = append(agrega, c)
				case h.Activa && mismaProgramada(h, n): // ya está aquí, igual y activa: no cambia ni pierde su permiso, aunque tenga aviso
					continue
				case h.PorConfirmar != n.PorConfirmar && mismaProgramada(h, n):
					c.Campos = []string{"porConfirmar"}
					cambia = append(cambia, c)
					if h.Activa {
						im.salen = append(im.salen, h)
					}
				case !mismaProgramada(h, n):
					c.Campos = []string{"accion", "cuando", "puerto", "switch", "valor"}
					c.Campos = slices.DeleteFunc(c.Campos, func(k string) bool {
						switch k {
						case "accion":
							return h.Accion == n.Accion
						case "cuando":
							return h.Cuando.Igual(n.Cuando)
						case "puerto":
							return h.Puerto == n.Puerto
						case "switch":
							return h.Switch == n.Switch
						}
						return textoDe(h.Valor) == textoDe(n.Valor)
					})
					cambia = append(cambia, c)
					if h.Activa {
						im.salen = append(im.salen, h)
					}
				default:
					continue
				}
				if n.PorConfirmar {
					im.porConfirmar = append(im.porConfirmar, n)
				} else {
					im.entran = append(im.entran, n)
				}
				im.nProgramadas++
			}
			for id, h := range activas {
				if !ya[id] {
					quita = append(quita, inventario.Cambio{Objeto: "programada", ID: id, Nombre: nombreProgramada(h)})
					if h.Activa {
						im.salen = append(im.salen, h)
					}
					im.cancelarProg = append(im.cancelarProg, h)
					im.nProgramadas++
				}
			}
		}
		for _, l := range [][]inventario.Cambio{agrega, cambia, quita, conflictos} {
			inventario.Ordenar(l)
		}
		slices.SortFunc(claves, func(x, y programadas.Programada) int { return strings.Compare(x.ID, y.ID) })

		// la huella: el archivo, lo guardado y la bandera
		j, err := json.Marshal(struct {
			Archivo any
			Aqui    inventario.Datos
			Sil     []auditoria.Silenciado
			Prog    []programadas.Programada
			Con     bool
		}{a.Datos, f.Datos(), sils, claves, con})
		if err != nil {
			return err
		}
		h := sha256.Sum256(j)

		r := &im.r
		r.Huella, r.Convertido, r.ConProgramadas = hex.EncodeToString(h[:]), false, con
		r.Desde.Formato, r.Desde.Version, r.Desde.Contrato, r.Desde.Exportado, r.Desde.Quien = a.Formato, a.Tonatiuh.Version, a.Tonatiuh.Contrato, a.Exportado, a.Quien
		r.Agrega, r.Cambia, r.Quita, r.Conflictos, r.Avisos = []api.CambioImportado{}, []api.CambioImportado{}, []api.CambioImportado{}, []api.CambioImportado{}, []api.AvisoImportacion{}
		for _, x := range []struct {
			de   []inventario.Cambio
			a    *[]api.CambioImportado
			suma *int
		}{{agrega, &r.Agrega, &im.totalCambios[0]}, {cambia, &r.Cambia, &im.totalCambios[1]}, {quita, &r.Quita, &im.totalCambios[2]}, {conflictos, &r.Conflictos, new(int)}} {
			for _, c := range x.de {
				y := cambioImportado(c)
				if c.Objeto == "programada" && x.a != &r.Quita {
					y.Programada = detalle[c.ID]
				}
				*x.a = append(*x.a, y)
			}
			*x.suma = len(x.de)
		}
		r.Avisos = s.avisosImportacion(datos, plan, con, len(traidas), len(im.porConfirmar))

		if ap == nil {
			return nil
		}
		if r.Huella != ap.huella {
			return fallo.Conflicto("cambio", "Algo cambió desde el simulacro: vuelve a simularlo").T("error.importar.cambio")
		}
		if n := len(conflictos); n > 0 {
			return fallo.Conflicto("conflicto", "Hay %d conflictos: resuélvelos antes de importar", n).T("error.importar.conflicto", "n", n)
		}
		if ap.antes, ap.grande, err = s.guardarAntes(ctx, f, sils, progs); err != nil {
			return err
		}
		for _, x := range im.ponerSil {
			if err := s.Silencios.PonerEn(ctx, tx, x); err != nil {
				return err
			}
		}
		for _, x := range im.quitarSil {
			if err := s.Silencios.QuitarEn(ctx, tx, x.Equipo, x.Hallazgo); err != nil {
				return err
			}
		}
		ahora := s.c.Ahora().UTC()
		for _, x := range im.entran {
			x.Creada, x.Vista = ap.dados[x.ID], ap.dados[x.ID]
			if err := s.Agenda.PonerEn(ctx, tx, x); err != nil {
				return err
			}
			im.ponerProg = append(im.ponerProg, x)
		}
		for _, x := range im.porConfirmar {
			x.Creada, x.Vista = ahora, ahora
			if err := s.Agenda.PonerEn(ctx, tx, x); err != nil {
				return err
			}
			im.ponerProg = append(im.ponerProg, x)
		}
		for _, x := range im.cancelarProg {
			x.Activa, x.PorConfirmar, x.Cancelada = false, false, &programadas.Cancelada{Quien: p.ses.Usuario, Cuando: ahora}
			if err := s.Agenda.PonerEn(ctx, tx, x); err != nil {
				return err
			}
			im.ponerProg = append(im.ponerProg, x)
		}
		t := im.totalCambios
		return s.Libro.Anotar(ctx, tx, bitacora.Asiento{Quien: p.ses.Usuario, Desde: p.ip, Que: "importar", OK: true,
			Detalle: fmt.Sprintf("%d agregados, %d cambiados, %d quitados (%d programadas) de un archivo de %s del %s; lo de antes en %s", t[0], t[1], t[2], im.nProgramadas,
				a.Quien, a.Exportado.UTC().Format(time.RFC3339), ap.antes)})
	})
	return im, err
}

// programable: una programada del archivo pasa lo mismo que al programarla aquí. Si no, qué campo y por qué.
// aviso: el que Programar pediría confirmar.
func (s *Servidor) programable(x programadas.Programada) (campo, mensaje string, t *textos.Texto, aviso *string) {
	if !ids.Valido(x.ID) {
		return "id", "No es un archivo exportado de Tonatiuh, o está dañado", &textos.Texto{Clave: "error.importar.formato", Datos: map[string]any{}}, nil
	}
	var sw *string
	if x.Switch != "" {
		sw = &x.Switch
	}
	clave, err := s.escribible(sw)
	if f := fallo.De(err); f != nil && f.Texto != nil {
		if f.Codigo == "no_existe" {
			return "switch", "No hay switch «" + x.Switch + "» en esta instalación", &textos.Texto{Clave: "importar.conflicto.switch", Datos: map[string]any{"clave": x.Switch}}, nil
		}
		return "switch", f.Mensaje, f.Texto, nil
	}
	if !x.Cuando.Valido() {
		return "cuando", "Falta la fecha o los días", &textos.Texto{Clave: "error.programada.cuando", Datos: map[string]any{}}, nil
	}
	d, errD := s.Acciones.DisponiblesDe(clave)
	aviso, no, tx := programable(d, errD, x.Accion, x.Puerto)
	if no != nil {
		return "puerto", *no, tx, nil
	}
	return "", "", nil, aviso
}

func (s *Servidor) avisosImportacion(d inventario.Datos, plan inventario.Plan, con bool, traidas, porConfirmar int) []api.AvisoImportacion {
	r := []api.AvisoImportacion{}
	aviso := func(mensaje string, t textos.Texto) {
		r = append(r, api.AvisoImportacion{Mensaje: mensaje, Textos: enAPI(textos.Textos{"mensaje": t})})
	}
	conAgente := map[string]bool{}
	for _, x := range s.Agentes.Ordenes() {
		conAgente[x.Equipo] = true
	}
	f := s.Inventario.Foto()
	for _, id := range plan.Retirados {
		if e := f.Equipo(id); e != nil && conAgente[id] {
			aviso("«"+e.Nombre+"» se retira y tiene agente: se revoca su credencial", textos.T("importar.aviso.agente", "nombre", e.Nombre))
		}
	}
	for _, c := range plan.Agrega {
		if i := slices.IndexFunc(d.Equipos, func(e *inventario.Equipo) bool { return e.ID == c.ID }); c.Objeto == "equipo" && i >= 0 && len(d.Equipos[i].Flujos) > 0 {
			aviso("«"+c.Nombre+"» es nuevo y tiene video: falta su contraseña", textos.T("importar.aviso.camara", "nombre", c.Nombre))
		}
	}
	if !con && traidas > 0 {
		m := fmt.Sprintf("Trae %d programadas: escriben en la red cuando les toque. Ni ellas ni las de aquí se tocan si no las pides", traidas)
		if traidas == 1 {
			m = "Trae 1 programada: escribe en la red cuando le toque. Ni ella ni las de aquí se tocan si no la pides"
		}
		aviso(m, textos.T("importar.aviso.programadas", "n", traidas))
	}
	if porConfirmar > 0 {
		m := fmt.Sprintf("%d programadas tienen aviso: entran desactivadas y se confirman con PIN en Programadas", porConfirmar)
		if porConfirmar == 1 {
			m = "1 programada tiene aviso: entra desactivada y se confirma con PIN en Programadas"
		}
		aviso(m, textos.T("importar.aviso.por_confirmar", "n", porConfirmar))
	}
	return r
}

// guardarAntes exporta lo que había a datos/importaciones: importarlo lo deja como estaba.
// Si pasa del tope, se guarda igual (es lo único que hay de antes) y se dice.
func (s *Servidor) guardarAntes(ctx context.Context, f *inventario.Foto, sils []auditoria.Silenciado, progs []programadas.Programada) (nombre string, grande bool, err error) {
	x, err := s.exportacion(ctx, f, sils, progs)
	if err != nil {
		return "", false, err
	}
	j, err := json.Marshal(x)
	if err != nil {
		return "", false, err
	}
	dir := filepath.Join(s.c.Datos, "importaciones")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", false, err
	}
	nombre = "antes-" + s.c.Ahora().UTC().Format("2006-01-02T15-04-05.000Z") + ".json"
	t, err := os.CreateTemp(dir, ".antes-")
	if err != nil {
		return "", false, err
	}
	_, err = t.Write(j)
	if err = errors.Join(err, t.Sync(), t.Close()); err == nil {
		err = os.Rename(t.Name(), filepath.Join(dir, nombre))
	}
	if err != nil {
		os.Remove(t.Name())
		return "", false, err
	}
	return nombre, len(j) > topeArchivo, nil
}

// podarAntes deja los más nuevos, y siempre el recién hecho: sin reloj propio, el servidor puede creer que los de antes son del futuro.
func (s *Servidor) podarAntes(nuevo string) {
	l, _ := filepath.Glob(filepath.Join(s.c.Datos, "importaciones", "antes-*.json"))
	l = slices.DeleteFunc(l, func(x string) bool { return filepath.Base(x) == nuevo })
	slices.Sort(l)
	for len(l) > guardarAntes-1 {
		if err := os.Remove(l[0]); err != nil {
			s.log.Error("importaciones", "error", err)
		}
		l = l[1:]
	}
}

func (s *Servidor) SimularImportacion(ctx context.Context, q api.SimularImportacionRequestObject) (api.SimularImportacionResponseObject, error) {
	a, err := s.leerArchivo(de(ctx).cuerpo)
	if err != nil {
		return nil, err
	}
	im, err := s.importar(ctx, a, o(q.Params.Programadas, false), nil)
	return api.SimularImportacion200JSONResponse(im.r), err
}

func (s *Servidor) Importar(ctx context.Context, q api.ImportarRequestObject) (api.ImportarResponseObject, error) {
	var cuerpo struct{ Archivo json.RawMessage }
	if err := json.Unmarshal(de(ctx).cuerpo, &cuerpo); err != nil {
		return nil, noEsExportacion()
	}
	a, err := s.leerArchivo(cuerpo.Archivo)
	if err != nil {
		return nil, err
	}
	con := o(q.Body.Programadas, false)
	antes, err := s.importar(ctx, a, con, nil) // antes de pedirle nada al ejecutor
	if err != nil {
		return nil, err
	}
	if antes.r.Huella != q.Body.Huella {
		return nil, fallo.Conflicto("cambio", "Algo cambió desde el simulacro: vuelve a simularlo").T("error.importar.cambio")
	}
	if n := len(antes.r.Conflictos); n > 0 {
		return nil, fallo.Conflicto("conflicto", "Hay %d conflictos: resuélvelos antes de importar", n).T("error.importar.conflicto", "n", n)
	}
	ap := &aplicacion{huella: q.Body.Huella}
	var im importacion
	hacer := func(dados map[string]time.Time) error {
		ap.dados = dados
		im, err = s.importar(ctx, a, con, ap)
		if err != nil && ap.antes != "" {
			os.Remove(filepath.Join(s.c.Datos, "importaciones", ap.antes))
		}
		return err
	}
	if len(antes.entran)+len(antes.salen) > 0 {
		err = s.Agenda.Importar(ctx, antes.entran, antes.salen, q.Params.XPin, hacer)
	} else {
		err = hacer(nil)
	}
	if err != nil {
		return nil, err
	}
	s.podarAntes(ap.antes)
	for _, x := range im.ponerProg {
		s.Agenda.Avisar(x)
	}
	t := im.totalCambios
	r := api.Importar200JSONResponse{Agregados: t[0], Cambiados: t[1], Quitados: t[2], Programadas: im.nProgramadas, Antes: ap.antes}
	if ap.grande {
		mb := topeArchivo >> 20
		r.Avisos = &[]api.AvisoImportacion{{Mensaje: fmt.Sprintf("Lo de antes pasa de %d MB: se guardó, pero no se podría volver a importar", mb),
			Textos: enAPI(textos.Textos{"mensaje": textos.T("importar.aviso.antes_grande", "mb", mb)})}}
	}
	return r, nil
}
