// nucleo: API, sesiones, inventario, historial, bitácora y eventos en vivo. Único que escribe las bases; no tiene credenciales de equipos.
//
//	nucleo -config /etc/tonatiuh/nucleo.json                    atiende
//	nucleo -config … -crear-admin jefe                          primer administrador (pide la contraseña)
//	nucleo -config … -importar inventario.yaml -casa casa.yaml  una sola vez; deja además los puertos protegidos para el ejecutor
//	nucleo -config … -historial anterior.db                    una sola vez, después de -importar y antes de empezar a recibir
//	nucleo -config … -historial-ha home-assistant_v2.db         una sola vez: caídas de internet y velocidades que conserve
//	nucleo -config … -respaldos-previos carpeta                 respaldos de equipos de la app anterior; se puede repetir, con el servicio detenido
//	nucleo -config … -reanclar "motivo"                         después de restaurar una copia: acepta la punta de la bitácora, con rastro
//	nucleo -verificar-exportada bitacora.ndjson -visto punta.json   en otra máquina: ¿sigue entera y contiene lo que aquí ya se vio?
//	nucleo -config … -verificar                                 recorre la bitácora; sale 1 si algo no cuadra
package main

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"sync"
	"sync/atomic"
	"time"
	_ "time/tzdata" // zona horaria aunque la imagen no la traiga

	"golang.org/x/term"

	"tonatiuh/backend/internal/acciones"
	"tonatiuh/backend/internal/agentes"
	"tonatiuh/backend/internal/arranque"
	"tonatiuh/backend/internal/auditoria"
	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/bloqueos"
	"tonatiuh/backend/internal/conector"
	"tonatiuh/backend/internal/eventos"
	"tonatiuh/backend/internal/firma"
	"tonatiuh/backend/internal/importador"
	"tonatiuh/backend/internal/informes"
	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/mantenimiento"
	"tonatiuh/backend/internal/migraciones"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/oui"
	"tonatiuh/backend/internal/paneles"
	"tonatiuh/backend/internal/primer"
	"tonatiuh/backend/internal/programadas"
	"tonatiuh/backend/internal/registro"
	"tonatiuh/backend/internal/reloj"
	"tonatiuh/backend/internal/respaldos"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/servidor"
	"tonatiuh/backend/internal/sesiones"
	"tonatiuh/backend/internal/tareas"
	"tonatiuh/backend/internal/textos"
	"tonatiuh/backend/internal/versiones"
	"tonatiuh/backend/internal/vivo"
)

type config struct {
	Escucha string         `json:"escucha"` // 127.0.0.1:8080, o unix:/run/…/api.sock; delante va la puerta con TLS
	Hosts   []string       `json:"hosts"`
	Puertas []netip.Prefix `json:"puertas"` // de quién se cree X-Forwarded-For
	Zona    string         `json:"zona"`    // vacía: la de TZ (la del host, que pone el instalador); sin TZ, UTC
	Datos   string         `json:"datos"`
	Syslog  string         `json:"syslog"`
	OUI     string         `json:"oui"`
	Ancla   string         `json:"ancla"`   // archivo del último renglón verificado de la bitácora, fuera de datos
	Avisos  string         `json:"avisos"`  // carpeta con lo que release deja dicho para Salud; sin ella, /avisos
	CA      string         `json:"ca"`      // la CA local de la puerta, para su huella en el primer arranque: ruta o URL (http://puerta:8081/ca.crt)
	Ajustes string         `json:"ajustes"` // carpeta de ajustes.json (0640), que lee el recolector; vacía, datos
	MQTT    *struct {
		Carpeta string `json:"carpeta"` // CA y certificado del broker de los agentes; mosquitto la monta y recarga (0.1)
	} `json:"mqtt"`
	Copias *struct {
		Destino       string   `json:"destino"`
		Destinatarios []string `json:"destinatarios"` // llaves públicas age; sin ninguna, no se copia (nunca en claro)
		Dias          []int    `json:"dias"`          // days of the month with a copy; empty: 1 and 15 (0.3)
	} `json:"copias"`
	Agentes *struct {
		Carpeta string `json:"carpeta"` // donde se deja agentes.json para que el host arme el passwd y la ACL de mosquitto
	} `json:"agentes"`
	Interno    string `json:"interno"` // socket para el recolector
	Recolector struct {
		Socket string `json:"socket"`
		Llave  string `json:"llave"`
	} `json:"recolector"`
	Ejecutor struct {
		Socket string `json:"socket"`
		Llave  string `json:"llave"`
	} `json:"ejecutor"`
}

func main() {
	log := registro.Nuevo(os.Stderr, slog.LevelInfo, "nucleo")
	slog.SetDefault(log)
	ruta := flag.String("config", "/etc/tonatiuh/nucleo.json", "configuración")
	admin := flag.String("crear-admin", "", "crear un administrador y salir")
	inv := flag.String("importar", "", "importar este inventario.yaml y salir")
	casa := flag.String("casa", "", "con -importar: el casa.yaml")
	prot := flag.String("protegidos", "protegidos.json", "con -importar: dónde dejar los puertos protegidos para el ejecutor")
	historial := flag.String("historial", "", "importar el historial de esta base de la app anterior (una copia) y salir")
	historialHA := flag.String("historial-ha", "", "importar caídas y velocidades de esta home-assistant_v2.db (una copia) y salir")
	previos := flag.String("respaldos-previos", "", "importar los respaldos de equipos de esta carpeta de la app anterior y salir")
	maqueta := flag.String("maqueta", "", "poner los rótulos acostados de este casa.yaml, y nada más, y salir")
	reanclar := flag.String("reanclar", "", "aceptar la punta actual de la bitácora tras restaurar, con este motivo, y salir")
	exportada := flag.String("verificar-exportada", "", "verificar una bitácora exportada (ndjson), sin base ni configuración, y salir")
	vistoEn := flag.String("visto", "bitacora-vista.json", "con -verificar-exportada: dónde recordar la última punta vista")
	verificar := flag.Bool("verificar", false, "verificar la bitácora y salir")
	flag.Parse()
	err := func() error {
		if *exportada != "" {
			v, err := bitacora.VerificarArchivo(*exportada, *vistoEn)
			if err == nil && !v.Integra {
				err = fmt.Errorf("la bitácora no cuadra en el renglón %d", *v.PrimeraFalla)
			}
			if err == nil {
				log.Info("bitácora exportada", "integra", true, "renglones", v.Renglones)
			}
			return err
		}
		var c config
		if err := arranque.LeerConfig(*ruta, &c); err != nil {
			return err
		}
		n, err := abrir(c, log)
		if err != nil {
			return err
		}
		defer n.cerrar()
		switch {
		case *admin != "":
			return n.crearAdmin(*admin)
		case *inv != "":
			return n.importar(*inv, *casa, *prot)
		case *historial != "":
			return importador.Historial(context.Background(), *historial, n.operacion, n.his, n.inv, n.bit, n.log)
		case *historialHA != "":
			return importador.HistorialHA(context.Background(), *historialHA, n.operacion, n.his, n.bit, n.log)
		case *previos != "":
			return n.importarRespaldos(c, *previos)
		case *maqueta != "":
			return n.maqueta(*maqueta, c.Datos)
		case *reanclar != "":
			return n.bit.Reanclar(context.Background(), *reanclar)
		case *verificar:
			return n.verificar()
		}
		return n.atender(c)
	}()
	if err != nil {
		log.Error("el núcleo terminó", "error", err)
		os.Exit(1)
	}
}

type nucleo struct {
	log               *slog.Logger
	zona              *time.Location
	operacion, series *base.Base
	bit               *bitacora.Bitacora
	ses               *sesiones.Servicio
	inv               *inventario.Inventario
	his               *series.Series
	avisar            func(string, string, int)
}

func abrir(c config, log *slog.Logger) (n *nucleo, err error) {
	if c.Datos == "" || len(c.Hosts) == 0 || c.Ancla == "" {
		return nil, errors.New("configuración incompleta: datos, hosts y ancla son obligatorios")
	}
	n = &nucleo{log: log, avisar: func(string, string, int) {}}
	if n.zona, err = time.LoadLocation(cmp.Or(c.Zona, os.Getenv("TZ"))); err != nil {
		return nil, err
	}
	if err = os.MkdirAll(c.Datos, 0o700); err != nil {
		return nil, err
	}
	ctx := context.Background()
	if n.operacion, err = base.Abrir(ctx, filepath.Join(c.Datos, "operacion.db"), migraciones.Operacion, time.Now); err != nil {
		return nil, err
	}
	if n.series, err = base.Abrir(ctx, filepath.Join(c.Datos, "series.db"), migraciones.Series, time.Now, base.Rapida); err != nil {
		return nil, errors.Join(err, n.operacion.Cerrar())
	}
	n.bit = bitacora.Nueva(n.operacion, c.Ancla, time.Now)
	if n.ses, err = sesiones.Nuevo(ctx, n.operacion, n.bit, time.Now); err == nil {
		if n.inv, err = inventario.Abrir(ctx, n.operacion, n.bit, time.Now, func(o, id string, r int) { n.avisar(o, id, r) }); err == nil {
			n.his, err = series.Abrir(ctx, n.series, time.Now, log)
		}
	}
	if err != nil {
		n.cerrar()
		return nil, err
	}
	return n, nil
}

func (n *nucleo) cerrar() {
	if err := errors.Join(n.operacion.Cerrar(), n.series.Cerrar()); err != nil {
		n.log.Error("cerrar bases", "error", err)
	}
}

func (n *nucleo) crearAdmin(usuario string) error {
	leer := func(que string) (string, error) {
		fmt.Fprint(os.Stderr, que)
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		return string(b), err
	}
	a, err := leer("Contraseña (12 caracteres o más): ")
	if err != nil {
		return err
	}
	b, err := leer("Repítela: ")
	if err != nil {
		return err
	}
	if a != b {
		return errors.New("no coinciden; no se guardó nada")
	}
	_, err = n.ses.Crear(context.Background(), sesiones.Datos{Usuario: usuario, Nombre: usuario, Rol: sesiones.Admin, Contrasena: &a}, "la consola", "127.0.0.1")
	return err
}

func (n *nucleo) importar(inv, casa, prot string) error {
	i, err := os.Open(inv)
	if err != nil {
		return err
	}
	defer i.Close()
	p, err := os.Open(casa)
	if err != nil {
		return err
	}
	defer p.Close()
	r, err := importador.Convertir(i, p)
	if err != nil {
		return err
	}
	j, err := json.MarshalIndent(r.Protegidos, "", " ")
	if err != nil {
		return err
	}
	if err := n.inv.Importar(context.Background(), inventario.Actor{Quien: "importador", Desde: "127.0.0.1"}, r.Importacion); err != nil {
		return err
	}
	for _, a := range r.Avisos {
		n.log.Warn("importación", "aviso", a)
	}
	n.log.Info("importado", "equipos", len(r.Equipos), "enlaces", len(r.Enlaces), "pisos", len(r.Pisos))
	return os.WriteFile(prot, append(j, '\n'), 0o600)
}

// maqueta: solo rellena; si un cuarto no casa no escribe nada. Se corre con el núcleo detenido y una copia hecha.
func (n *nucleo) maqueta(ruta, datos string) error {
	k, err := arranque.Candado(datos, true)
	if err != nil {
		return fmt.Errorf("detén el núcleo primero: %w", err)
	}
	defer k.Close()
	f, err := os.Open(ruta)
	if err != nil {
		return err
	}
	defer f.Close()
	l, err := importador.Acostados(f)
	if err != nil {
		return err
	}
	puestos, mal, err := n.inv.PonerRotulos(context.Background(), inventario.Actor{Quien: "la consola", Desde: "127.0.0.1"}, l)
	for _, m := range mal {
		n.log.Error("rótulo que no casa", "cual", m)
	}
	if err == nil && len(mal) > 0 {
		err = errors.New("hay rótulos que no casan: no se escribió nada")
	}
	n.log.Info("rótulos acostados", "puestos", puestos, "en el archivo", len(l))
	return err
}

func (n *nucleo) importarRespaldos(c config, carpeta string) error {
	k, saltados, err := respaldos.Nuevos(filepath.Join(c.Datos, "respaldos"), n.operacion, n.bit, time.Now, n.log, nil, nil).Importar(context.Background(), carpeta, n.zona)
	for _, s := range saltados {
		n.log.Warn("respaldo sin importar", "cual", s)
	}
	n.log.Info("respaldos importados", "nuevos", k)
	return err
}

func (n *nucleo) verificar() error {
	v, err := n.bit.Verificar(context.Background())
	if err != nil {
		return err
	}
	n.log.Info("bitácora", "integra", v.Integra, "renglones", v.Renglones)
	if !v.Integra {
		return fmt.Errorf("la bitácora no cuadra en el renglón %d", *v.PrimeraFalla)
	}
	return nil
}

func (n *nucleo) atender(c config) error {
	if err := n.despliegue(); err != nil {
		return err
	}
	candado, err := arranque.Candado(c.Datos, false)
	if err != nil { // no detiene a la casa
		n.log.Error("candado", "error", err)
	} else {
		defer candado.Close()
	}
	debug.SetGCPercent(50) // memoria por CPU: el núcleo está casi siempre quieto
	ctx, fin := arranque.Contexto()
	defer fin()
	llaveR, err := firma.LeerLlave(c.Recolector.Llave)
	if err != nil {
		return err
	}
	llaveE, err := firma.LeerLlave(c.Ejecutor.Llave)
	if err != nil {
		return err
	}
	ejec, rec := firma.NuevoCliente(c.Ejecutor.Socket, llaveE), firma.NuevoCliente(c.Recolector.Socket, llaveR)
	s, err := servidor.Nuevo(servidor.Config{Hosts: c.Hosts, Puertas: c.Puertas, Zona: n.zona, Syslog: c.Syslog, Version: arranque.Version, Commit: arranque.Commit, Ahora: time.Now,
		Datos: c.Datos, Avisos: cmp.Or(c.Avisos, "/avisos"), CA: c.CA, Ajustes: c.Ajustes}, n.log)
	if err != nil {
		return err
	}
	hayAdmin, err := n.ses.HayAdmin(ctx)
	if err != nil {
		return err
	}
	if s.Primer, err = primer.Abrir(c.Datos, time.Now, hayAdmin); err != nil {
		return err
	}
	if s.Desde, err = servidor.Arranco(ctx, n.operacion, arranque.Version, time.Now()); err != nil {
		n.log.Error("no se sabe desde cuándo corre esta versión", "error", err) // Acerca va sin «desde»
	}
	var v *vivo.Vivo
	centro := eventos.Nuevo(func(si bool) {
		if v != nil {
			v.EnVivo(si)
		}
	})
	av := &avisador{s: s, c: centro, ctx: ctx, log: n.log, pendiente: make(chan struct{}, 1), que: map[string]bool{}}
	software, err := versiones.Nuevo(ctx, n.operacion, time.Now, n.log)
	if err != nil {
		return err
	}
	avisos := av.avisos()
	avisos.Version = func(l []lectura.Version) { software.Recibir(ctx, l) }
	carpetaAgentes := ""
	if c.Agentes != nil {
		carpetaAgentes = c.Agentes.Carpeta
	}
	if s.Agentes, err = agentes.Nuevo(ctx, n.operacion, n.bit, carpetaAgentes, time.Now); err != nil {
		return err
	}
	if v, err = vivo.Nuevo(ctx, n.his, n.inv.Foto, time.Now, n.log, avisos); err != nil {
		return err
	}
	v.Agentes = s.Agentes.Ordenes
	n.inv.AlQuitar = func(ctx context.Context, tx base.Consultor, equipo string, a inventario.Actor) (func(), error) {
		return s.Agentes.QuitarEn(ctx, tx, equipo, a.Quien, a.Desde)
	}
	n.avisar = func(o, id string, r int) {
		centro.Publicar("inventario", map[string]any{"objeto": o, "id": id, "revision": r})
		av.marcar("resumen")
	}
	s.Sesiones, s.Libro, s.Inventario, s.Series, s.Vivo, s.Eventos, s.Recolector, s.OUI = n.ses, n.bit, n.inv, n.his, v, centro, rec, oui.Nueva(c.OUI)
	s.Acciones = acciones.Nuevas(ctx, ejec, n.operacion, n.bit, time.Now, n.log, func(e ordenes.Estado) {
		centro.PublicarPara("accion", s.Accion(e), s.AccionPared(e))
		if e.Fase != ordenes.EnCurso {
			s.Cambio("linea", "switch")
		}
		av.marcar("resumen")
	})
	s.Tareas = tareas.Nuevo(time.Now, func(t tareas.Tarea) { centro.Publicar("tarea", s.Tarea(t)); av.marcar("resumen") })
	s.Acciones.Tareas = s.Tareas
	s.Acciones.AvisarPlan = func(p acciones.Plan) {
		x, err := s.Plan(p)
		if err != nil {
			n.log.Error("plan", "error", err)
			return
		}
		centro.PublicarPara("plan", x, servidor.PlanPared(x))
		if p.Fase != ordenes.EnCurso {
			s.Cambio("linea", "switch")
		}
		av.marcar("resumen")
	}
	pedir := func(cl *firma.Cliente, ruta string) respaldos.Fuente {
		return func(ctx context.Context) (d []byte, err error) {
			err = cl.Pedir(ctx, "POST", ruta, nil, &d)
			return d, err
		}
	}
	s.Respaldos = respaldos.Nuevos(filepath.Join(c.Datos, "respaldos"), n.operacion, n.bit, time.Now, n.log,
		map[string]respaldos.Fuente{"switch": pedir(ejec, "/config/"+ordenes.Corriendo), "ewc": pedir(rec, "/ewc/config")},
		map[string]respaldos.Fuente{"switch": pedir(ejec, "/config/"+ordenes.Arranque)})
	s.Respaldos.Tareas = s.Tareas
	s.Respaldos.Otros, s.Respaldos.NombreOtro = s.Acciones.Escriben, s.NombreSwitch // los demás switches con escritura
	s.Respaldos.DeOtro = func(clave, cual string) respaldos.Fuente { return pedir(ejec, "/config/"+cual+"?switch="+clave) }
	s.Respaldos.ListoOtro = func(ctx context.Context, clave string) error {
		return ejec.Pedir(ctx, "GET", "/config?switch="+clave, nil, nil)
	}
	s.Respaldos.Ocupado = func(equipo string) (bool, int64) {
		if equipo != "switch" && !slices.Contains(s.Acciones.Escriben(), equipo) {
			return false, 0
		}
		return s.Acciones.Cambiando()
	}
	s.Respaldos.Guardado = func(equipo string) {
		s.Cambio("auditoria", equipo)
		s.Cambio("linea", equipo)
	}
	n.agenda(ctx, s, centro, av.marcar, software)
	s.Silencios = auditoria.NuevosSilencios(n.operacion, n.bit, time.Now)
	s.Respaldos.Listo = map[string]func(context.Context) error{"switch": func(ctx context.Context) (err error) {
		for range 15 { // al desplegar, el ejecutor puede tardar en abrir su socket: eso no es una falla del respaldo
			if err = ejec.Pedir(ctx, "GET", "/config", nil, nil); !errors.Is(err, firma.ErrSinServicio) {
				break
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(2 * time.Second):
			}
		}
		return err
	}}
	h, err := s.Manejador()
	if err != nil {
		return err
	}
	debug.FreeOSMemory() // el contrato ya se leyó
	if err := recuperar(ctx, s); err != nil {
		return err
	}
	interno, err := firma.Escuchar(c.Interno)
	if err != nil {
		return err
	}
	l, err := escuchar(c.Escucha)
	if err != nil {
		return errors.Join(err, interno.Close())
	}
	var wg sync.WaitGroup
	hora := reloj.Nueva(filepath.Join(c.Datos, "reloj.json"), time.Now)
	propios := n.tareas(ctx, &wg, c, v, hora)
	s.Propios = func() []informes.Hallazgo { return append(propios(), s.Respaldos.Hallazgos(ctx)...) }
	wg.Go(func() {
		arranque.Cada(ctx, n.log, "respaldo semanal", time.Hour, func(ctx context.Context) error {
			ok, err := hora.Confiable()
			return errors.Join(err, s.Respaldos.Automatico(ctx, ok))
		})
	})
	if c.MQTT != nil { // los nombres y las IP del certificado, los mismos con que se llega a la API
		m := mantenimiento.CertMQTT{Carpeta: c.MQTT.Carpeta, Ahora: time.Now}
		for _, h := range c.Hosts {
			if net.ParseIP(h) != nil {
				m.IPs = append(m.IPs, h)
			} else {
				m.Nombres = append(m.Nombres, h)
			}
		}
		wg.Go(func() {
			arranque.Cada(ctx, n.log, "certificado del MQTT", 12*time.Hour, func(context.Context) error { _, err := m.Revisar(); return err })
		})
	}
	if c.Copias != nil { // días 1 y 15: las dos bases (copia consistente), los ajustes del primer arranque y los bloques de los conectores (sin secretos), cifrados con age
		r := mantenimiento.Respaldo{Destino: c.Copias.Destino, Destinatarios: c.Copias.Destinatarios, Ahora: func() time.Time { return time.Now().In(n.zona) },
			Taller: filepath.Join(c.Datos, "copia-en-preparacion"), // private: the plain-text databases never sit next to the copies
			Dias:   c.Copias.Dias, HoraBuena: hora.Confiable,       // pruning only with a trusted clock (audit 0.3)
			// what the databases point to: switch configuration backups and floor backgrounds (audit 0.3 D5)
			Carpetas: map[string]string{"respaldos": filepath.Join(c.Datos, "respaldos"), "fondos": filepath.Join(c.Datos, "fondos")},
			Preparar: func(d string) error {
				err := errors.Join(n.operacion.Copiar(ctx, filepath.Join(d, "operacion.db")), n.series.Copiar(ctx, filepath.Join(d, "series.db")))
				for _, a := range []string{servidor.ArchivoAjustes, conector.ArchivoBloques} {
					if b, e := os.ReadFile(filepath.Join(cmp.Or(c.Ajustes, c.Datos), a)); e == nil {
						err = errors.Join(err, os.WriteFile(filepath.Join(d, a), b, 0o600))
					}
				}
				return err
			}}
		wg.Go(func() {
			// every minute: a copy asked for (copias/pedir) doesn't wait an hour; otherwise it is a stat or two
			arranque.Cada(ctx, n.log, "copia cifrada", time.Minute, func(ctx context.Context) error { _, err := r.Correr(ctx); return err })
		})
	}
	if err := s.MoverAjustes(ctx); err != nil { // 0.1 → 0.2: ajustes.json estaba en datos; sin él, el recolector no ve lo contestado
		n.log.Error("no se pudo pasar ajustes.json a su carpeta", "error", err)
	}
	wg.Go(func() { // 0.2: una vez, en cuanto conteste el recolector; después solo comprueba que el archivo está
		arranque.Cada(ctx, n.log, "migrar los bloques de los conectores", 30*time.Second, s.MigrarConectores)
	})
	wg.Go(func() {
		arranque.Cada(ctx, n.log, "PIN del ejecutor", 30*time.Second, func(ctx context.Context) error {
			return revisarPIN(ctx, ejec, n.ses.HayAdmin, s.Primer)
		})
	})
	wg.Go(func() {
		arranque.Cada(ctx, n.log, "respaldos en vivo", 30*time.Second, func(ctx context.Context) error { s.Respaldos.Revisar(ctx); return nil })
	})
	wg.Go(func() {
		arranque.Cada(ctx, n.log, "acciones del switch", 30*time.Second, func(context.Context) error { s.Acciones.Refrescar(); return nil })
	})
	wg.Go(func() { arranque.Cada(ctx, n.log, "cambios programados", 5*time.Second, s.Agenda.Revisar) })
	wg.Go(func() { av.correr() })
	wg.Go(func() {
		if err := arranque.Servir(ctx, interno, firma.Exigir(llaveR, time.Now, v.Interno()), 30*time.Second); err != nil {
			n.log.Error("socket interno", "error", err)
			fin()
		}
	})
	go func() { <-ctx.Done(); s.Terminar() }()
	n.log.Info("escuchando", "escucha", c.Escucha, "version", arranque.Version)
	err = arranque.Servir(ctx, l, h, 0)
	fin()
	wg.Wait()
	s.Acciones.Esperar()
	s.Bloqueos.Esperar()
	return errors.Join(err, n.his.Vaciar(context.Background(), true))
}

// agenda de los cambios programados, paneles y bloqueos, unidos a lo demás.
func (n *nucleo) agenda(ctx context.Context, s *servidor.Servidor, centro *eventos.Centro, marcar func(string), software *versiones.Servicio) {
	s.Juegos = paneles.Nuevos(n.operacion, n.bit)
	s.Juegos.Avisar = func(usuario string, paredes []string, panel string, revision int) {
		centro.PublicarSolo("inventario", map[string]any{"objeto": "panel", "id": panel, "revision": revision}, append(paredes, usuario)...)
	}
	s.Agenda = programadas.Nuevo(n.operacion, n.bit, s.Acciones, n.zona, time.Now, reloj.Sincronizado, n.log)
	s.Agenda.EsAdmin = n.ses.EsAdmin
	s.Agenda.Avisar = func(p programadas.Programada) {
		x, err := s.Programada(p)
		if err != nil {
			n.log.Error("programada", "error", err)
			return
		}
		centro.PublicarSinPared("programada", x)
		marcar("resumen")
	}
	s.Acciones.AlCerrar = s.Agenda.Cerrada
	s.Bloqueos = bloqueos.Nuevo(ctx, n.operacion, n.bit, s.Acciones, time.Now, n.log)
	s.Bloqueos.Avisar = func(c bloqueos.Cambio) {
		x, err := s.CambioBloqueo(c)
		if err != nil {
			n.log.Error("bloqueo", "error", err)
			return
		}
		centro.PublicarSinPared("bloqueoWifi", x)
	}
	s.Bloqueos.Lista = func() {
		centro.PublicarSinPared("inventario", map[string]any{"objeto": "bloqueos", "id": "", "revision": 0})
	}
	s.Bloqueos.Linea = func() { s.Cambio("linea", "ewc") }
	s.Software = software
	software.Casar, software.Nombre = s.Casar, s.EnLinea
	software.Cambio = func(equipo string) {
		s.Cambio("equipo", equipo)
		_, en := s.EnLinea(equipo)
		s.Cambio("linea", en)
	}
}

// recuperar lo que quedó en curso: primero los programados, que se cuelgan de su acción.
func recuperar(ctx context.Context, s *servidor.Servidor) error {
	return errors.Join(s.Agenda.Recuperar(ctx), s.Acciones.Recuperar(ctx), s.Bloqueos.Recuperar(ctx))
}

// despliegue anota en la bitácora cuando arranca una versión distinta de la anterior (también al volver atrás).
func (n *nucleo) despliegue() error {
	return anotarDespliegue(context.Background(), n.operacion, n.bit, arranque.Version+" "+arranque.Commit)
}

func anotarDespliegue(ctx context.Context, op *base.Base, bit *bitacora.Bitacora, version string) error {
	return op.Tx(ctx, func(tx base.Consultor) error {
		var antes string
		err := tx.QueryRowContext(ctx, "SELECT valor FROM ajustes WHERE clave = 'version'").Scan(&antes)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if antes == version {
			return nil
		}
		if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO ajustes VALUES ('version', ?)", version); err != nil {
			return err
		}
		return bit.Anotar(ctx, tx, bitacora.Asiento{Quien: "despliegue", Desde: "127.0.0.1", Que: "despliegue", Objeto: bitacora.Texto("nucleo"), Antes: bitacora.Texto(antes), Despues: &version, OK: true})
	})
}

func escuchar(e string) (net.Listener, error) {
	if len(e) > 5 && e[:5] == "unix:" {
		return firma.Escuchar(e[5:])
	}
	return net.Listen("tcp", e)
}

func (n *nucleo) tareas(ctx context.Context, wg *sync.WaitGroup, c config, v *vivo.Vivo, hora *reloj.Guardia) func() []informes.Hallazgo {
	cada := func(que string, d time.Duration, f func(context.Context) error) {
		wg.Go(func() { arranque.Cada(ctx, n.log, que, d, f) })
	}
	cada("escribir historial", 15*time.Second, func(ctx context.Context) error { return n.his.Vaciar(ctx, false) })
	cada("resumir y podar", time.Hour, func(ctx context.Context) error {
		ok, err := hora.Confiable()
		if err == nil && !ok {
			n.log.Warn("todavía no se poda: se observa la hora un día entero (recién instalada, o la hora saltó) y sigue sola")
		}
		err = errors.Join(err, n.his.Mantener(ctx, ok))
		if ok { // revisions too, with the same clock guard (audit 0.3)
			_, e := n.inv.PodarRevisiones(ctx, time.Now().AddDate(0, 0, -series.DiasLargo))
			err = errors.Join(err, e)
		}
		return err
	})
	cada("sesiones vencidas", time.Hour, n.ses.Podar)
	cada("vigilar", 30*time.Second, func(context.Context) error { v.Vigilar(); return nil }) // lo que dejó de llegar también cambia estados
	var falla atomic.Int64                                                                   // primer renglón que no cuadra
	cada("verificar bitácora", 24*time.Hour, func(ctx context.Context) error {
		x, err := n.bit.Verificar(ctx)
		if err == nil && !x.Integra {
			falla.Store(*x.PrimeraFalla)
			err = fmt.Errorf("la bitácora no cuadra en el renglón %d", *x.PrimeraFalla)
		}
		return err
	})
	return func() (r []informes.Hallazgo) {
		if f := falla.Load(); f > 0 {
			r = append(r, informes.Hallazgo{Nivel: "problema", Regla: "bitacora", Objeto: "Bitácora", Que: fmt.Sprintf("No cuadra en el renglón %d: alguien la alteró o la base se dañó", f), Revisar: "Comparar con la copia más reciente",
				Textos: textos.Textos{"objeto": textos.T("hallazgo.objeto.bitacora"), "que": textos.T("hallazgo.bitacora.que", "renglon", f), "revisar": textos.T("hallazgo.bitacora.revisar")}})
		}
		if i, err := os.Stat(n.operacion.Ruta); err == nil && i.Size() > maxBitacora {
			r = append(r, informes.Hallazgo{Nivel: "info", Regla: "bitacora_grande", Objeto: "Bitácora", Que: fmt.Sprintf("La base de operación pesa %d MB", i.Size()>>20), Revisar: "La bitácora no se poda: exportarla y decidir qué archivar",
				Textos: textos.Textos{"objeto": textos.T("hallazgo.objeto.bitacora"), "que": textos.T("hallazgo.bitacora_grande.que", "mb", i.Size()>>20), "revisar": textos.T("hallazgo.bitacora_grande.revisar")}})
		}
		return append(r, avisos(cmp.Or(c.Avisos, "/avisos"), n.zona)...)
	}
}

const maxBitacora = 100 << 20

// avisador junta los cambios que obligan a recalcular la portada: a lo más uno por segundo.
type avisador struct {
	s         *servidor.Servidor
	c         *eventos.Centro
	ctx       context.Context
	log       *slog.Logger
	mu        sync.Mutex
	que       map[string]bool
	pendiente chan struct{}
}

func (a *avisador) marcar(que string) {
	a.mu.Lock()
	a.que[que] = true
	a.mu.Unlock()
	select {
	case a.pendiente <- struct{}{}:
	default:
	}
}

func (a *avisador) correr() {
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-a.pendiente:
		}
		a.mu.Lock()
		que := a.que
		a.que = map[string]bool{}
		a.mu.Unlock()
		if a.c.Abiertos() > 0 {
			a.publicar(que)
		}
		select {
		case <-a.ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

func (a *avisador) publicar(que map[string]bool) {
	if que["internet"] {
		if i, err := a.s.InternetAhora(a.ctx); err == nil {
			a.c.Publicar("internet", i)
		}
	}
	if que["bambu"] {
		if b, err := a.s.BambuAhora(); err == nil {
			a.c.Publicar("bambu", b)
		}
		if len(que) == 1 { // el resumen no la trae
			return
		}
	}
	if r, err := a.s.Resumen(a.ctx); err == nil {
		a.c.PublicarPara("resumen", r, servidor.ResumenPared(r))
	} else if a.ctx.Err() == nil {
		a.log.Error("resumen", "error", err)
	}
}

// trafico de un switch para el evento; el de otro lleva además su clave.
func trafico(t time.Time, ps []lectura.Puerto) map[string]any {
	l := []map[string]any{}
	for _, p := range ps {
		if p.EntradaBps != nil && p.SalidaBps != nil {
			l = append(l, map[string]any{"puerto": p.Puerto, "entradaBps": *p.EntradaBps, "salidaBps": *p.SalidaBps})
		}
	}
	return map[string]any{"cuando": t.UTC(), "puertos": l}
}

func (a *avisador) avisos() vivo.Avisos {
	return vivo.Avisos{
		Estado: func(id, estado string, desde time.Time) {
			a.c.Publicar("estado", map[string]any{"equipo": id, "estado": estado, "desde": desde})
		},
		Trafico: func(t time.Time, ps []lectura.Puerto) { a.c.Publicar("trafico", trafico(t, ps)) },
		TraficoDe: func(c string, t time.Time, ps []lectura.Puerto) {
			x := trafico(t, ps)
			x["switch"] = c
			a.c.Publicar("trafico", x)
		},
		Red: func(e series.Evento) {
			tipo := "wifi"
			if e.Tipo == "puerto" || e.Tipo == "velocidad" || e.Tipo == "poe" {
				tipo = "puerto"
			}
			a.c.Publicar(tipo, a.s.EventoRed(e))
		},
		Cambio: a.marcar,
		Fuente: func(f vivo.Fuente) {
			a.s.PublicarFuente(f)
		},
	}
}

// revisarPIN: con la cuenta admin creada y el ejecutor sin PIN (por ejemplo, no contestó al terminar el asistente), el asistente se
// reanuda con un código nuevo para fijarlo; si no, el panel quedaría sin PIN y sin asistente. Si el ejecutor no contesta, no se sabe.
func revisarPIN(ctx context.Context, e acciones.Ejecutor, hayAdmin func(context.Context) (bool, error), p *primer.Primer) error {
	sinPIN := func() (bool, error) {
		c, fin := context.WithTimeout(ctx, 10*time.Second) // bajo el candado del primer arranque: que no lo retenga de más
		defer fin()
		var x map[string]bool
		if err := e.Pedir(c, "GET", "/salud", nil, &x); err != nil {
			return false, err
		}
		return !x["pin"], nil
	}
	// Todo bajo el candado de terminar: una lectura de antes de que el asistente fijara el PIN y cerrara no puede reabrirlo.
	return p.Revisar(func() (bool, error) {
		if si, err := sinPIN(); err != nil || !si {
			return false, err
		}
		if si, err := hayAdmin(ctx); err != nil || !si {
			return false, err
		}
		return sinPIN() // otra vez, justo antes de reabrir
	})
}
