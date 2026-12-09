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

	"tonatiuh/backend/internal/actions"
	"tonatiuh/backend/internal/agents"
	"tonatiuh/backend/internal/audit"
	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/backups"
	"tonatiuh/backend/internal/blocks"
	"tonatiuh/backend/internal/bootstrap"
	"tonatiuh/backend/internal/clock"
	"tonatiuh/backend/internal/connector"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/events"
	"tonatiuh/backend/internal/firstrun"
	"tonatiuh/backend/internal/importer"
	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/live"
	"tonatiuh/backend/internal/logging"
	"tonatiuh/backend/internal/maintenance"
	"tonatiuh/backend/internal/migrations"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/oui"
	"tonatiuh/backend/internal/panels"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/reports"
	"tonatiuh/backend/internal/scheduled"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/server"
	"tonatiuh/backend/internal/sessions"
	"tonatiuh/backend/internal/signing"
	"tonatiuh/backend/internal/tasks"
	"tonatiuh/backend/internal/texts"
	"tonatiuh/backend/internal/versions"
)

type config struct {
	Listen         string         `json:"escucha"` // 127.0.0.1:8080, o unix:/run/…/api.sock; delante va la puerta con TLS
	Hosts          []string       `json:"hosts"`
	TrustedProxies []netip.Prefix `json:"puertas"` // de quién se cree X-Forwarded-For
	Timezone       string         `json:"zona"`    // vacía: la de TZ (la del host, que pone el instalador); sin TZ, UTC
	Data           string         `json:"datos"`
	Syslog         string         `json:"syslog"`
	OUI            string         `json:"oui"`
	Anchor         string         `json:"ancla"`   // archivo del último renglón verificado de la bitácora, fuera de datos
	Notices        string         `json:"avisos"`  // carpeta con lo que release deja dicho para Salud; sin ella, /avisos
	CA             string         `json:"ca"`      // la CA local de la puerta, para su huella en el primer arranque: ruta o URL (http://puerta:8081/ca.crt)
	Settings       string         `json:"ajustes"` // carpeta de ajustes.json (0640), que lee el recolector; vacía, datos
	MQTT           *struct {
		Folder string `json:"carpeta"` // CA y certificado del broker de los agentes; mosquitto la monta y recarga (0.1)
	} `json:"mqtt"`
	Archives *struct {
		Destination string   `json:"destino"`
		Recipients  []string `json:"destinatarios"` // llaves públicas age; sin ninguna, no se copia (nunca en claro)
		Days        []int    `json:"dias"`          // days of the month with a copy; empty: 1 and 15 (0.3)
	} `json:"copias"`
	Agents *struct {
		Folder string `json:"carpeta"` // donde se deja agentes.json para que el host arme el passwd y la ACL de mosquitto
	} `json:"agentes"`
	Internal  string `json:"interno"` // socket para el recolector
	Collector struct {
		Socket string `json:"socket"`
		Key    string `json:"llave"`
	} `json:"recolector"`
	Executor struct {
		Socket string `json:"socket"`
		Key    string `json:"llave"`
	} `json:"ejecutor"`
}

func main() {
	log := logging.New(os.Stderr, slog.LevelInfo, "nucleo")
	slog.SetDefault(log)
	rpath := flag.String("config", "/etc/tonatiuh/nucleo.json", "configuración")
	admin := flag.String("crear-admin", "", "crear un administrador y salir")
	inv := flag.String("importar", "", "importar este inventario.yaml y salir")
	home := flag.String("casa", "", "con -importar: el casa.yaml")
	prot := flag.String("protegidos", "protegidos.json", "con -importar: dónde dejar los puertos protegidos para el ejecutor")
	history := flag.String("historial", "", "importar el historial de esta base de la app anterior (una copia) y salir")
	haHistory := flag.String("historial-ha", "", "importar caídas y velocidades de esta home-assistant_v2.db (una copia) y salir")
	previous := flag.String("respaldos-previos", "", "importar los respaldos de equipos de esta carpeta de la app anterior y salir")
	layout := flag.String("maqueta", "", "poner los rótulos acostados de este casa.yaml, y nada más, y salir")
	reanchor := flag.String("reanclar", "", "aceptar la punta actual de la bitácora tras restaurar, con este motivo, y salir")
	exported := flag.String("verificar-exportada", "", "verificar una bitácora exportada (ndjson), sin base ni configuración, y salir")
	seenIn := flag.String("visto", "bitacora-vista.json", "con -verificar-exportada: dónde recordar la última punta vista")
	verify := flag.Bool("verificar", false, "verificar la bitácora y salir")
	flag.Parse()
	err := func() error {
		if *exported != "" {
			v, err := auditlog.VerifyFile(*exported, *seenIn)
			if err == nil && !v.Intact {
				err = fmt.Errorf("la bitácora no cuadra en el renglón %d", *v.FirstFailure)
			}
			if err == nil {
				log.Info("bitácora exportada", "integra", true, "renglones", v.Lines)
			}
			return err
		}
		var c config
		if err := bootstrap.ReadConfig(*rpath, &c); err != nil {
			return err
		}
		n, err := open(c, log)
		if err != nil {
			return err
		}
		defer n.closeFn()
		switch {
		case *admin != "":
			return n.createAdmin(*admin)
		case *inv != "":
			return n.imp(*inv, *home, *prot)
		case *history != "":
			return importer.History(context.Background(), *history, n.operations, n.his, n.inv, n.bit, n.log)
		case *haHistory != "":
			return importer.HAHistory(context.Background(), *haHistory, n.operations, n.his, n.bit, n.log)
		case *previous != "":
			return n.importBackups(c, *previous)
		case *layout != "":
			return n.layout(*layout, c.Data)
		case *reanchor != "":
			return n.bit.Reanchor(context.Background(), *reanchor)
		case *verify:
			return n.verify()
		}
		return n.serve(c)
	}()
	if err != nil {
		log.Error("el núcleo terminó", "error", err)
		os.Exit(1)
	}
}

type core struct {
	log                *slog.Logger
	timezone           *time.Location
	operations, series *db.Base
	bit                *auditlog.AuditLog
	ses                *sessions.Service
	inv                *inventory.Inventory
	his                *series.Series
	notify             func(string, string, int)
}

func open(c config, log *slog.Logger) (n *core, err error) {
	if c.Data == "" || len(c.Hosts) == 0 || c.Anchor == "" {
		return nil, errors.New("configuración incompleta: datos, hosts y ancla son obligatorios")
	}
	n = &core{log: log, notify: func(string, string, int) {}}
	if n.timezone, err = time.LoadLocation(cmp.Or(c.Timezone, os.Getenv("TZ"))); err != nil {
		return nil, err
	}
	if err = os.MkdirAll(c.Data, 0o700); err != nil {
		return nil, err
	}
	ctx := context.Background()
	if n.operations, err = db.Open(ctx, filepath.Join(c.Data, "operacion.db"), migrations.Operations, time.Now); err != nil {
		return nil, err
	}
	if n.series, err = db.Open(ctx, filepath.Join(c.Data, "series.db"), migrations.Series, time.Now, db.Fast); err != nil {
		return nil, errors.Join(err, n.operations.Close())
	}
	n.bit = auditlog.New(n.operations, c.Anchor, time.Now)
	if n.ses, err = sessions.New(ctx, n.operations, n.bit, time.Now); err == nil {
		if n.inv, err = inventory.Open(ctx, n.operations, n.bit, time.Now, func(or, id string, r int) { n.notify(or, id, r) }); err == nil {
			n.his, err = series.Open(ctx, n.series, time.Now, log)
		}
	}
	if err != nil {
		n.closeFn()
		return nil, err
	}
	return n, nil
}

func (n *core) closeFn() {
	if err := errors.Join(n.operations.Close(), n.series.Close()); err != nil {
		n.log.Error("cerrar bases", "error", err)
	}
}

func (n *core) createAdmin(user string) error {
	read := func(what string) (string, error) {
		fmt.Fprint(os.Stderr, what)
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		return string(b), err
	}
	a, err := read("Contraseña (12 caracteres o más): ")
	if err != nil {
		return err
	}
	b, err := read("Repítela: ")
	if err != nil {
		return err
	}
	if a != b {
		return errors.New("no coinciden; no se guardó nada")
	}
	_, err = n.ses.Create(context.Background(), sessions.Data{User: user, Name: user, Role: sessions.Admin, Password: &a}, "la consola", "127.0.0.1")
	return err
}

func (n *core) imp(inv, home, prot string) error {
	i, err := os.Open(inv)
	if err != nil {
		return err
	}
	defer i.Close()
	p, err := os.Open(home)
	if err != nil {
		return err
	}
	defer p.Close()
	r, err := importer.Convert(i, p)
	if err != nil {
		return err
	}
	j, err := json.MarshalIndent(r.Protected, "", " ")
	if err != nil {
		return err
	}
	if err := n.inv.Import(context.Background(), inventory.Actor{Who: "importador", Since: "127.0.0.1"}, r.Import); err != nil {
		return err
	}
	for _, a := range r.Notices {
		n.log.Warn("importación", "aviso", a)
	}
	n.log.Info("importado", "equipos", len(r.Devices), "enlaces", len(r.Links), "pisos", len(r.Floors))
	return os.WriteFile(prot, append(j, '\n'), 0o600)
}

// maqueta: solo rellena; si un cuarto no casa no escribe nada. Se corre con el núcleo detenido y una copia hecha.
func (n *core) layout(rpath, data string) error {
	k, err := bootstrap.Lock(data, true)
	if err != nil {
		return fmt.Errorf("detén el núcleo primero: %w", err)
	}
	defer k.Close()
	f, err := os.Open(rpath)
	if err != nil {
		return err
	}
	defer f.Close()
	l, err := importer.Sleeping(f)
	if err != nil {
		return err
	}
	assigned, bad, err := n.inv.SetLabels(context.Background(), inventory.Actor{Who: "la consola", Since: "127.0.0.1"}, l)
	for _, m := range bad {
		n.log.Error("rótulo que no casa", "cual", m)
	}
	if err == nil && len(bad) > 0 {
		err = errors.New("hay rótulos que no casan: no se escribió nada")
	}
	n.log.Info("rótulos acostados", "puestos", assigned, "en el archivo", len(l))
	return err
}

func (n *core) importBackups(c config, folder string) error {
	k, skipped, err := backups.New(filepath.Join(c.Data, "respaldos"), n.operations, n.bit, time.Now, n.log, nil, nil).Import(context.Background(), folder, n.timezone)
	for _, s := range skipped {
		n.log.Warn("respaldo sin importar", "cual", s)
	}
	n.log.Info("respaldos importados", "nuevos", k)
	return err
}

func (n *core) verify() error {
	v, err := n.bit.Verify(context.Background())
	if err != nil {
		return err
	}
	n.log.Info("bitácora", "integra", v.Intact, "renglones", v.Lines)
	if !v.Intact {
		return fmt.Errorf("la bitácora no cuadra en el renglón %d", *v.FirstFailure)
	}
	return nil
}

func (n *core) serve(c config) error {
	if err := n.deployment(); err != nil {
		return err
	}
	lock, err := bootstrap.Lock(c.Data, false)
	if err != nil { // no detiene a la casa
		n.log.Error("candado", "error", err)
	} else {
		defer lock.Close()
	}
	debug.SetGCPercent(50) // memoria por CPU: el núcleo está casi siempre quieto
	ctx, end := bootstrap.Context()
	defer end()
	rKey, err := signing.ReadKey(c.Collector.Key)
	if err != nil {
		return err
	}
	eKey, err := signing.ReadKey(c.Executor.Key)
	if err != nil {
		return err
	}
	exec, rec := signing.NewClient(c.Executor.Socket, eKey), signing.NewClient(c.Collector.Socket, rKey)
	s, err := server.New(server.Config{Hosts: c.Hosts, TrustedProxies: c.TrustedProxies, Timezone: n.timezone, Syslog: c.Syslog, Version: bootstrap.Version, Commit: bootstrap.Commit, Now: time.Now,
		Data: c.Data, Notices: cmp.Or(c.Notices, "/avisos"), CA: c.CA, Settings: c.Settings}, n.log)
	if err != nil {
		return err
	}
	hasAdmin, err := n.ses.HasAdmin(ctx)
	if err != nil {
		return err
	}
	if s.First, err = firstrun.Open(c.Data, time.Now, hasAdmin); err != nil {
		return err
	}
	if s.Since, err = server.Started(ctx, n.operations, bootstrap.Version, time.Now()); err != nil {
		n.log.Error("no se sabe desde cuándo corre esta versión", "error", err) // Acerca va sin «desde»
	}
	var v *live.LiveHub
	center := events.New(func(yes bool) {
		if v != nil {
			v.Live(yes)
		}
	})
	av := &notifier{s: s, c: center, ctx: ctx, log: n.log, pending: make(chan struct{}, 1), what: map[string]bool{}}
	software, err := versions.New(ctx, n.operations, time.Now, n.log)
	if err != nil {
		return err
	}
	notices := av.notices()
	notices.Version = func(l []reading.Version) { software.Receive(ctx, l) }
	agentsFolder := ""
	if c.Agents != nil {
		agentsFolder = c.Agents.Folder
	}
	if s.Agents, err = agents.New(ctx, n.operations, n.bit, agentsFolder, time.Now); err != nil {
		return err
	}
	if v, err = live.New(ctx, n.his, n.inv.Snapshot, time.Now, n.log, notices); err != nil {
		return err
	}
	v.Agents = s.Agents.Orders
	n.inv.OnRemove = func(ctx context.Context, tx db.Querier, device string, a inventory.Actor) (func(), error) {
		return s.Agents.RemoveIn(ctx, tx, device, a.Who, a.Since)
	}
	n.notify = func(or, id string, r int) {
		center.Publish("inventario", map[string]any{"objeto": or, "id": id, "revision": r})
		av.mark("resumen")
	}
	s.Sessions, s.Book, s.Inventory, s.Series, s.LiveHub, s.Events, s.Collector, s.OUI = n.ses, n.bit, n.inv, n.his, v, center, rec, oui.New(c.OUI)
	s.Actions = actions.New(ctx, exec, n.operations, n.bit, time.Now, n.log, func(e orders.State) {
		center.PublishFor("accion", s.Action(e), s.WallAction(e))
		if e.Phase != orders.InProgress {
			s.Change("linea", "switch")
		}
		av.mark("resumen")
	})
	s.Tasks = tasks.New(time.Now, func(t tasks.Task) { center.Publish("tarea", s.Task(t)); av.mark("resumen") })
	s.Actions.Tasks = s.Tasks
	s.Actions.NotifyPlan = func(p actions.Plan) {
		x, err := s.Plan(p)
		if err != nil {
			n.log.Error("plan", "error", err)
			return
		}
		center.PublishFor("plan", x, server.WallPlan(x))
		if p.Phase != orders.InProgress {
			s.Change("linea", "switch")
		}
		av.mark("resumen")
	}
	ask := func(cl *signing.Client, rpath string) backups.Source {
		return func(ctx context.Context) (d []byte, err error) {
			err = cl.Request(ctx, "POST", rpath, nil, &d)
			return d, err
		}
	}
	s.Backups = backups.New(filepath.Join(c.Data, "respaldos"), n.operations, n.bit, time.Now, n.log,
		map[string]backups.Source{"switch": ask(exec, "/config/"+orders.Running), "ewc": ask(rec, "/ewc/config")},
		map[string]backups.Source{"switch": ask(exec, "/config/"+orders.Start)})
	s.Backups.Tasks = s.Tasks
	s.Backups.Others, s.Backups.OtherName = s.Actions.Write, s.SwitchName // los demás switches con escritura
	s.Backups.FromOther = func(keyName, which string) backups.Source { return ask(exec, "/config/"+which+"?switch="+keyName) }
	s.Backups.OtherReady = func(ctx context.Context, keyName string) error {
		return exec.Request(ctx, "GET", "/config?switch="+keyName, nil, nil)
	}
	s.Backups.Busy = func(device string) (bool, int64) {
		if device != "switch" && !slices.Contains(s.Actions.Write(), device) {
			return false, 0
		}
		return s.Actions.Changing()
	}
	s.Backups.Saved = func(device string) {
		s.Change("auditoria", device)
		s.Change("linea", device)
	}
	n.scheduler(ctx, s, center, av.mark, software)
	s.Silences = audit.NewSilences(n.operations, n.bit, time.Now)
	s.Backups.Ready = map[string]func(context.Context) error{"switch": func(ctx context.Context) (err error) {
		for range 15 { // al desplegar, el ejecutor puede tardar en abrir su socket: eso no es una falla del respaldo
			if err = exec.Request(ctx, "GET", "/config", nil, nil); !errors.Is(err, signing.ErrNoService) {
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
	h, err := s.Handler()
	if err != nil {
		return err
	}
	debug.FreeOSMemory() // el contrato ya se leyó
	if err := recover(ctx, s); err != nil {
		return err
	}
	internal, err := signing.Listen(c.Internal)
	if err != nil {
		return err
	}
	l, err := listen(c.Listen)
	if err != nil {
		return errors.Join(err, internal.Close())
	}
	var wg sync.WaitGroup
	hour := clock.New(filepath.Join(c.Data, "reloj.json"), time.Now)
	own := n.tasks(ctx, &wg, c, v, hour)
	s.Own = func() []reports.Finding { return append(own(), s.Backups.Findings(ctx)...) }
	wg.Go(func() {
		bootstrap.Every(ctx, n.log, "respaldo semanal", time.Hour, func(ctx context.Context) error {
			ok, err := hour.Trusted()
			return errors.Join(err, s.Backups.Automatic(ctx, ok))
		})
	})
	if c.MQTT != nil { // los nombres y las IP del certificado, los mismos con que se llega a la API
		m := maintenance.CertMQTT{Folder: c.MQTT.Folder, Now: time.Now}
		for _, h := range c.Hosts {
			if net.ParseIP(h) != nil {
				m.IPs = append(m.IPs, h)
			} else {
				m.Names = append(m.Names, h)
			}
		}
		wg.Go(func() {
			bootstrap.Every(ctx, n.log, "certificado del MQTT", 12*time.Hour, func(context.Context) error { _, err := m.Review(); return err })
		})
	}
	if c.Archives != nil { // días 1 y 15: las dos bases (copia consistente), los ajustes del primer arranque y los bloques de los conectores (sin secretos), cifrados con age
		r := maintenance.Backup{Destination: c.Archives.Destination, Recipients: c.Archives.Recipients, Now: func() time.Time { return time.Now().In(n.timezone) },
			Workshop: filepath.Join(c.Data, "copia-en-preparacion"), // private: the plain-text databases never sit next to the copies
			Days:     c.Archives.Days, GoodHour: hour.Trusted,       // pruning only with a trusted clock (audit 0.3)
			// what the databases point to: switch configuration backups and floor backgrounds (audit 0.3 D5)
			Folders: map[string]string{"respaldos": filepath.Join(c.Data, "respaldos"), "fondos": filepath.Join(c.Data, "fondos")},
			Prepare: func(d string) error {
				err := errors.Join(n.operations.Copy(ctx, filepath.Join(d, "operacion.db")), n.series.Copy(ctx, filepath.Join(d, "series.db")))
				for _, a := range []string{server.SettingsFile, connector.BlocksFile} {
					if b, e := os.ReadFile(filepath.Join(cmp.Or(c.Settings, c.Data), a)); e == nil {
						err = errors.Join(err, os.WriteFile(filepath.Join(d, a), b, 0o600))
					}
				}
				return err
			}}
		wg.Go(func() {
			// every minute: a copy asked for (copias/pedir) doesn't wait an hour; otherwise it is a stat or two
			bootstrap.Every(ctx, n.log, "copia cifrada", time.Minute, func(ctx context.Context) error { _, err := r.Run(ctx); return err })
		})
	}
	if err := s.MoveSettings(ctx); err != nil { // 0.1 → 0.2: ajustes.json estaba en datos; sin él, el recolector no ve lo contestado
		n.log.Error("no se pudo pasar ajustes.json a su carpeta", "error", err)
	}
	wg.Go(func() { // 0.2: una vez, en cuanto conteste el recolector; después solo comprueba que el archivo está
		bootstrap.Every(ctx, n.log, "migrar los bloques de los conectores", 30*time.Second, s.MigrateConnectors)
	})
	wg.Go(func() {
		bootstrap.Every(ctx, n.log, "PIN del ejecutor", 30*time.Second, func(ctx context.Context) error {
			return reviewPIN(ctx, exec, n.ses.HasAdmin, s.First)
		})
	})
	wg.Go(func() {
		bootstrap.Every(ctx, n.log, "respaldos en vivo", 30*time.Second, func(ctx context.Context) error { s.Backups.Review(ctx); return nil })
	})
	wg.Go(func() {
		bootstrap.Every(ctx, n.log, "acciones del switch", 30*time.Second, func(context.Context) error { s.Actions.Refresh(); return nil })
	})
	wg.Go(func() { bootstrap.Every(ctx, n.log, "cambios programados", 5*time.Second, s.Scheduler.Review) })
	wg.Go(func() { av.run() })
	wg.Go(func() {
		if err := bootstrap.Serve(ctx, internal, signing.Require(rKey, time.Now, v.Internal()), 30*time.Second); err != nil {
			n.log.Error("socket interno", "error", err)
			end()
		}
	})
	go func() { <-ctx.Done(); s.Finish() }()
	n.log.Info("escuchando", "escucha", c.Listen, "version", bootstrap.Version)
	err = bootstrap.Serve(ctx, l, h, 0)
	end()
	wg.Wait()
	s.Actions.Wait()
	s.Blocks.Wait()
	return errors.Join(err, n.his.Empty(context.Background(), true))
}

// agenda de los cambios programados, paneles y bloqueos, unidos a lo demás.
func (n *core) scheduler(ctx context.Context, s *server.Server, center *events.Center, mark func(string), software *versions.Service) {
	s.Sets = panels.New(n.operations, n.bit)
	s.Sets.Notify = func(user string, walls []string, panel string, revision int) {
		center.PublishOnly("inventario", map[string]any{"objeto": "panel", "id": panel, "revision": revision}, append(walls, user)...)
	}
	s.Scheduler = scheduled.New(n.operations, n.bit, s.Actions, n.timezone, time.Now, clock.Synced, n.log)
	s.Scheduler.IsAdmin = n.ses.IsAdmin
	s.Scheduler.Notify = func(p scheduled.Scheduled) {
		x, err := s.Scheduled(p)
		if err != nil {
			n.log.Error("programada", "error", err)
			return
		}
		center.PublishWithoutWall("programada", x)
		mark("resumen")
	}
	s.Actions.OnClose = s.Scheduler.Closed
	s.Blocks = blocks.New(ctx, n.operations, n.bit, s.Actions, time.Now, n.log)
	s.Blocks.Notify = func(c blocks.Change) {
		x, err := s.BlockChange(c)
		if err != nil {
			n.log.Error("bloqueo", "error", err)
			return
		}
		center.PublishWithoutWall("bloqueoWifi", x)
	}
	s.Blocks.List = func() {
		center.PublishWithoutWall("inventario", map[string]any{"objeto": "bloqueos", "id": "", "revision": 0})
	}
	s.Blocks.Timeline = func() { s.Change("linea", "ewc") }
	s.Software = software
	software.Match, software.Name = s.Match, s.Online
	software.Change = func(device string) {
		s.Change("equipo", device)
		_, in := s.Online(device)
		s.Change("linea", in)
	}
}

// recuperar lo que quedó en curso: primero los programados, que se cuelgan de su acción.
func recover(ctx context.Context, s *server.Server) error {
	return errors.Join(s.Scheduler.Recover(ctx), s.Actions.Recover(ctx), s.Blocks.Recover(ctx))
}

// despliegue anota en la bitácora cuando arranca una versión distinta de la anterior (también al volver atrás).
func (n *core) deployment() error {
	return recordDeployment(context.Background(), n.operations, n.bit, bootstrap.Version+" "+bootstrap.Commit)
}

func recordDeployment(ctx context.Context, op *db.Base, bit *auditlog.AuditLog, version string) error {
	return op.Tx(ctx, func(tx db.Querier) error {
		var before string
		err := tx.QueryRowContext(ctx, "SELECT valor FROM ajustes WHERE clave = 'version'").Scan(&before)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if before == version {
			return nil
		}
		if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO ajustes VALUES ('version', ?)", version); err != nil {
			return err
		}
		return bit.Record(ctx, tx, auditlog.AuditEntry{Who: "despliegue", Since: "127.0.0.1", What: "despliegue", Object: auditlog.Text("nucleo"), Before: auditlog.Text(before), After: &version, OK: true})
	})
}

func listen(e string) (net.Listener, error) {
	if len(e) > 5 && e[:5] == "unix:" {
		return signing.Listen(e[5:])
	}
	return net.Listen("tcp", e)
}

func (n *core) tasks(ctx context.Context, wg *sync.WaitGroup, c config, v *live.LiveHub, hour *clock.Guard) func() []reports.Finding {
	every := func(what string, d time.Duration, f func(context.Context) error) {
		wg.Go(func() { bootstrap.Every(ctx, n.log, what, d, f) })
	}
	every("escribir historial", 15*time.Second, func(ctx context.Context) error { return n.his.Empty(ctx, false) })
	every("resumir y podar", time.Hour, func(ctx context.Context) error {
		ok, err := hour.Trusted()
		if err == nil && !ok {
			n.log.Warn("todavía no se poda: se observa la hora un día entero (recién instalada, o la hora saltó) y sigue sola")
		}
		err = errors.Join(err, n.his.Keep(ctx, ok))
		if ok { // revisions too, with the same clock guard (audit 0.3)
			_, e := n.inv.PruneRevisions(ctx, time.Now().AddDate(0, 0, -series.LengthDays))
			err = errors.Join(err, e)
		}
		return err
	})
	every("sesiones vencidas", time.Hour, n.ses.Prune)
	every("vigilar", 30*time.Second, func(context.Context) error { v.Watch(); return nil }) // lo que dejó de llegar también cambia estados
	var failure atomic.Int64                                                                // primer renglón que no cuadra
	every("verificar bitácora", 24*time.Hour, func(ctx context.Context) error {
		x, err := n.bit.Verify(ctx)
		if err == nil && !x.Intact {
			failure.Store(*x.FirstFailure)
			err = fmt.Errorf("la bitácora no cuadra en el renglón %d", *x.FirstFailure)
		}
		return err
	})
	return func() (r []reports.Finding) {
		if f := failure.Load(); f > 0 {
			r = append(r, reports.Finding{Level: "problema", Rule: "bitacora", Object: "Bitácora", What: fmt.Sprintf("No cuadra en el renglón %d: alguien la alteró o la base se dañó", f), Review: "Comparar con la copia más reciente",
				Texts: texts.Texts{"objeto": texts.T("hallazgo.objeto.bitacora"), "que": texts.T("hallazgo.bitacora.que", "renglon", f), "revisar": texts.T("hallazgo.bitacora.revisar")}})
		}
		if i, err := os.Stat(n.operations.Path); err == nil && i.Size() > maxAuditLog {
			r = append(r, reports.Finding{Level: "info", Rule: "bitacora_grande", Object: "Bitácora", What: fmt.Sprintf("La base de operación pesa %d MB", i.Size()>>20), Review: "La bitácora no se poda: exportarla y decidir qué archivar",
				Texts: texts.Texts{"objeto": texts.T("hallazgo.objeto.bitacora"), "que": texts.T("hallazgo.bitacora_grande.que", "mb", i.Size()>>20), "revisar": texts.T("hallazgo.bitacora_grande.revisar")}})
		}
		return append(r, notices(cmp.Or(c.Notices, "/avisos"), n.timezone)...)
	}
}

const maxAuditLog = 100 << 20

// avisador junta los cambios que obligan a recalcular la portada: a lo más uno por segundo.
type notifier struct {
	s       *server.Server
	c       *events.Center
	ctx     context.Context
	log     *slog.Logger
	mu      sync.Mutex
	what    map[string]bool
	pending chan struct{}
}

func (a *notifier) mark(what string) {
	a.mu.Lock()
	a.what[what] = true
	a.mu.Unlock()
	select {
	case a.pending <- struct{}{}:
	default:
	}
}

func (a *notifier) run() {
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-a.pending:
		}
		a.mu.Lock()
		what := a.what
		a.what = map[string]bool{}
		a.mu.Unlock()
		if a.c.OpenSet() > 0 {
			a.publish(what)
		}
		select {
		case <-a.ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

func (a *notifier) publish(what map[string]bool) {
	if what["internet"] {
		if i, err := a.s.InternetNow(a.ctx); err == nil {
			a.c.Publish("internet", i)
		}
	}
	if what["bambu"] {
		if b, err := a.s.BambuNow(); err == nil {
			a.c.Publish("bambu", b)
		}
		if len(what) == 1 { // el resumen no la trae
			return
		}
	}
	if r, err := a.s.Summary(a.ctx); err == nil {
		a.c.PublishFor("resumen", r, server.WallSummary(r))
	} else if a.ctx.Err() == nil {
		a.log.Error("resumen", "error", err)
	}
}

// trafico de un switch para el evento; el de otro lleva además su clave.
func traffic(t time.Time, ps []reading.Port) map[string]any {
	l := []map[string]any{}
	for _, p := range ps {
		if p.InBps != nil && p.OutBps != nil {
			l = append(l, map[string]any{"puerto": p.Port, "entradaBps": *p.InBps, "salidaBps": *p.OutBps})
		}
	}
	return map[string]any{"cuando": t.UTC(), "puertos": l}
}

func (a *notifier) notices() live.Notices {
	return live.Notices{
		State: func(id, state string, since time.Time) {
			a.c.Publish("estado", map[string]any{"equipo": id, "estado": state, "desde": since})
		},
		Traffic: func(t time.Time, ps []reading.Port) { a.c.Publish("trafico", traffic(t, ps)) },
		TrafficOf: func(c string, t time.Time, ps []reading.Port) {
			x := traffic(t, ps)
			x["switch"] = c
			a.c.Publish("trafico", x)
		},
		Network: func(e series.Event) {
			typ := "wifi"
			if e.Type == "puerto" || e.Type == "velocidad" || e.Type == "poe" {
				typ = "puerto"
			}
			a.c.Publish(typ, a.s.NetworkEvent(e))
		},
		Change: a.mark,
		Source: func(f live.Source) {
			a.s.PublishSource(f)
		},
	}
}

// revisarPIN: con la cuenta admin creada y el ejecutor sin PIN (por ejemplo, no contestó al terminar el asistente), el asistente se
// reanuda con un código nuevo para fijarlo; si no, el panel quedaría sin PIN y sin asistente. Si el ejecutor no contesta, no se sabe.
func reviewPIN(ctx context.Context, e actions.Executor, hasAdmin func(context.Context) (bool, error), p *firstrun.First) error {
	noPIN := func() (bool, error) {
		c, end := context.WithTimeout(ctx, 10*time.Second) // bajo el candado del primer arranque: que no lo retenga de más
		defer end()
		var x map[string]bool
		if err := e.Request(c, "GET", "/salud", nil, &x); err != nil {
			return false, err
		}
		return !x["pin"], nil
	}
	// Todo bajo el candado de terminar: una lectura de antes de que el asistente fijara el PIN y cerrara no puede reabrirlo.
	return p.Review(func() (bool, error) {
		if yes, err := noPIN(); err != nil || !yes {
			return false, err
		}
		if yes, err := hasAdmin(ctx); err != nil || !yes {
			return false, err
		}
		return noPIN() // otra vez, justo antes de reabrir
	})
}
