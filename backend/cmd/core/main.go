// core: API, sessions, inventory, history, audit log and live events. The only one that writes the databases; it holds no device credentials.
//
//	core -config /etc/tonatiuh/core.json                       serve
//	core -config … -create-admin jefe                          first administrator (asks for the password)
//	core -config … -import inventario.yaml -home casa.yaml     once; also leaves the protected ports for the executor
//	core -config … -import-history anterior.db                 once, after -import and before starting to receive
//	core -config … -import-ha-history home-assistant_v2.db     once: internet outages and speeds it kept
//	core -config … -import-config-backups folder               device backups from the previous app; can be repeated, with the service stopped
//	core -config … -reanchor "reason"                          after restoring a copy: accepts the audit log's tip, with a trace
//	core -verify-exported audit-log.ndjson -seen tip.json      on another machine: is it still whole, and does it hold what was already seen here?
//	core -config … -verify                                     walks the audit log; exits 1 if something doesn't add up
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
	_ "time/tzdata" // time zones even if the image doesn't ship them
	"tonatiuh/backend/internal/upgrade"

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
	Listen         string         `json:"listen"` // 127.0.0.1:8080, or unix:/run/…/api.sock; the TLS gateway sits in front
	Hosts          []string       `json:"hosts"`
	TrustedProxies []netip.Prefix `json:"trustedProxies"` // whose X-Forwarded-For is believed
	Timezone       string         `json:"timezone"`       // empty: the one in TZ (the host's, set by the installer); without TZ, UTC
	Data           string         `json:"data"`
	Syslog         string         `json:"syslog"`
	OUI            string         `json:"oui"`
	Anchor         string         `json:"anchor"`   // file with the audit log's last verified line, outside data
	Notices        string         `json:"notices"`  // folder with what release leaves for Health; without it, /notices
	CA             string         `json:"ca"`       // the gateway's local CA, for its fingerprint at first run: path or URL (http://gateway:8081/ca.crt)
	Settings       string         `json:"settings"` // folder of settings.json (0640), read by the collector; empty, data
	MQTT           *struct {
		Folder string `json:"folder"` // CA and certificate of the agents' broker; mosquitto mounts and reloads it (0.1)
	} `json:"mqtt"`
	Archives *struct {
		Destination string   `json:"destination"`
		Recipients  []string `json:"recipients"` // age public keys; with none, nothing is copied (never in the clear)
		Days        []int    `json:"days"`       // days of the month with a copy; empty: 1 and 15 (0.3)
	} `json:"archives"`
	Agents *struct {
		Folder string `json:"folder"` // where agents.json is left for the host to build mosquitto's passwd and ACL
	} `json:"agents"`
	Internal  string `json:"internal"` // socket for the collector
	Collector struct {
		Socket string `json:"socket"`
		Key    string `json:"key"`
	} `json:"collector"`
	Executor struct {
		Socket string `json:"socket"`
		Key    string `json:"key"`
	} `json:"executor"`
}

func main() {
	log := logging.New(os.Stderr, slog.LevelInfo, "core")
	slog.SetDefault(log)
	rpath := flag.String("config", "/etc/tonatiuh/core.json", "configuration")
	admin := flag.String("create-admin", "", "create an administrator and exit")
	inv := flag.String("import", "", "import this inventario.yaml and exit")
	home := flag.String("home", "", "with -import: the casa.yaml")
	prot := flag.String("protected", "protected.json", "with -import: where to leave the protected ports for the executor")
	history := flag.String("import-history", "", "import the history from this database of the previous app (a copy) and exit")
	haHistory := flag.String("import-ha-history", "", "import outages and speeds from this home-assistant_v2.db (a copy) and exit")
	previous := flag.String("import-config-backups", "", "import the device backups from this folder of the previous app and exit")
	layout := flag.String("layout", "", "set the lying labels from this casa.yaml, and nothing else, and exit")
	reanchor := flag.String("reanchor", "", "accept the audit log's current tip after a restore, with this reason, and exit")
	exported := flag.String("verify-exported", "", "verify an exported audit log (ndjson), with no database or configuration, and exit")
	seenIn := flag.String("seen", "audit-log-seen.json", "with -verify-exported: where to remember the last tip seen")
	verify := flag.Bool("verify", false, "verify the audit log and exit")
	upgradeRoot := flag.String("upgrade", "", "take this installed 0.3.x root (/opt/tonatiuh) to 0.4: files all or nothing, then its databases migrated; exit. Services stopped")
	flag.Parse()
	err := func() error {
		if *upgradeRoot != "" {
			r, err := upgrade.From03(*upgradeRoot)
			if err != nil {
				return err
			}
			if err := upgrade.Databases(context.Background(), *upgradeRoot); err != nil {
				return err
			}
			log.Info("upgrade from 0.3", "changed", r.Changed, "renamed", len(r.Renamed), "rewritten", len(r.Rewrote))
			return nil
		}
		if *exported != "" {
			v, err := auditlog.VerifyFile(*exported, *seenIn)
			if err == nil && !v.Intact {
				err = fmt.Errorf("the audit log breaks at line %d", *v.FirstFailure)
			}
			if err == nil {
				log.Info("exported audit log", "intact", true, "lines", v.Lines)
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
		log.Error("the core stopped", "error", err)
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
		return nil, errors.New("incomplete configuration: data, hosts and anchor are required")
	}
	n = &core{log: log, notify: func(string, string, int) {}}
	if n.timezone, err = time.LoadLocation(cmp.Or(c.Timezone, os.Getenv("TZ"))); err != nil {
		return nil, err
	}
	if err = os.MkdirAll(c.Data, 0o700); err != nil {
		return nil, err
	}
	ctx := context.Background()
	if n.operations, err = db.Open(ctx, filepath.Join(c.Data, "operations.db"), migrations.Operations, time.Now); err != nil {
		return nil, err
	}
	if n.series, err = db.Open(ctx, filepath.Join(c.Data, "series.db"), migrations.Series, time.Now, db.Fast); err != nil {
		return nil, errors.Join(err, n.operations.Close())
	}
	n.bit = auditlog.New(n.operations, c.Anchor, time.Now)
	if n.ses, err = sessions.New(ctx, n.operations, n.bit, time.Now); err == nil {
		if n.inv, err = inventory.Open(ctx, n.operations, n.bit, time.Now, func(o, id string, r int) { n.notify(o, id, r) }); err == nil {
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
		n.log.Error("close databases", "error", err)
	}
}

func (n *core) createAdmin(user string) error {
	read := func(what string) (string, error) {
		fmt.Fprint(os.Stderr, what)
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		return string(b), err
	}
	a, err := read("Password (12 characters or more): ")
	if err != nil {
		return err
	}
	b, err := read("Repeat it: ")
	if err != nil {
		return err
	}
	if a != b {
		return errors.New("they don't match; nothing was saved")
	}
	_, err = n.ses.Create(context.Background(), sessions.Data{User: user, Name: user, Role: sessions.Admin, Password: &a}, "console", "127.0.0.1")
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
	if err := n.inv.Import(context.Background(), inventory.Actor{Who: "importer", Since: "127.0.0.1"}, r.Import); err != nil {
		return err
	}
	for _, a := range r.Notices {
		n.log.Warn("import", "warning", a)
	}
	n.log.Info("imported", "devices", len(r.Devices), "links", len(r.Links), "floors", len(r.Floors))
	return os.WriteFile(prot, append(j, '\n'), 0o600)
}

// layout only fills in; if a room doesn't match it writes nothing. Run it with the core stopped and a copy made.
func (n *core) layout(rpath, data string) error {
	k, err := bootstrap.Lock(data, true)
	if err != nil {
		return fmt.Errorf("stop the core first: %w", err)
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
	assigned, bad, err := n.inv.SetLabels(context.Background(), inventory.Actor{Who: "console", Since: "127.0.0.1"}, l)
	for _, m := range bad {
		n.log.Error("label that doesn't match", "which", m)
	}
	if err == nil && len(bad) > 0 {
		err = errors.New("some labels don't match: nothing was written")
	}
	n.log.Info("lying labels", "assigned", assigned, "inFile", len(l))
	return err
}

func (n *core) importBackups(c config, folder string) error {
	k, skipped, err := backups.New(filepath.Join(c.Data, "backups"), n.operations, n.bit, time.Now, n.log, nil, nil).Import(context.Background(), folder, n.timezone)
	for _, s := range skipped {
		n.log.Warn("backup not imported", "which", s)
	}
	n.log.Info("backups imported", "new", k)
	return err
}

func (n *core) verify() error {
	v, err := n.bit.Verify(context.Background())
	if err != nil {
		return err
	}
	n.log.Info("auditLog", "intact", v.Intact, "lines", v.Lines)
	if !v.Intact {
		return fmt.Errorf("the audit log breaks at line %d", *v.FirstFailure)
	}
	return nil
}

func (n *core) serve(c config) error {
	if err := n.deployment(); err != nil {
		return err
	}
	lock, err := bootstrap.Lock(c.Data, false)
	if err != nil { // doesn't stop the house
		n.log.Error("lock", "error", err)
	} else {
		defer lock.Close()
	}
	debug.SetGCPercent(50) // memory over CPU: the core is almost always idle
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
	s, err := server.New(server.Config{Hosts: c.Hosts, TrustedProxies: c.TrustedProxies, Timezone: n.timezone, Syslog: c.Syslog, Version: bootstrap.Version, Commit: bootstrap.Commit, Repo: bootstrap.Repo, Now: time.Now,
		Data: c.Data, Notices: cmp.Or(c.Notices, "/notices"), CA: c.CA, Settings: c.Settings}, n.log)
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
		n.log.Error("unknown since when this version runs", "error", err) // About goes without «since»
	}
	var v *live.LiveHub
	center := events.New(func(si bool) {
		if v != nil {
			v.Live(si)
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
	n.notify = func(o, id string, r int) {
		center.Publish("inventory", map[string]any{"object": o, "id": id, "revision": r})
		av.mark("summary")
	}
	s.Sessions, s.Book, s.Inventory, s.Series, s.LiveHub, s.Events, s.Collector, s.OUI = n.ses, n.bit, n.inv, n.his, v, center, rec, oui.New(c.OUI)
	s.Actions = actions.New(ctx, exec, n.operations, n.bit, time.Now, n.log, func(e orders.State) {
		center.PublishFor("action", s.Action(e), s.WallAction(e))
		if e.Phase != orders.InProgress {
			s.Change("line", "switch")
		}
		av.mark("summary")
	})
	s.Tasks = tasks.New(time.Now, func(t tasks.Task) { center.Publish("task", s.Task(t)); av.mark("summary") })
	s.Actions.Tasks = s.Tasks
	s.Actions.NotifyPlan = func(p actions.Plan) {
		x, err := s.Plan(p)
		if err != nil {
			n.log.Error("plan", "error", err)
			return
		}
		center.PublishFor("plan", x, server.WallPlan(x))
		if p.Phase != orders.InProgress {
			s.Change("line", "switch")
		}
		av.mark("summary")
	}
	ask := func(cl *signing.Client, rpath string) backups.Source {
		return func(ctx context.Context) (d []byte, err error) {
			err = cl.Request(ctx, "POST", rpath, nil, &d)
			return d, err
		}
	}
	s.Backups = backups.New(filepath.Join(c.Data, "backups"), n.operations, n.bit, time.Now, n.log,
		map[string]backups.Source{"switch": ask(exec, "/config/"+orders.Running), "ewc": ask(rec, "/ewc/config")},
		map[string]backups.Source{"switch": ask(exec, "/config/"+orders.Start)})
	s.Backups.Tasks = s.Tasks
	s.Backups.Others, s.Backups.OtherName = s.Actions.Write, s.SwitchName // the other switches with write access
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
		s.Change("audit", device)
		s.Change("line", device)
	}
	n.scheduler(ctx, s, center, av.mark, software)
	s.Silences = audit.NewSilences(n.operations, n.bit, time.Now)
	s.Backups.Ready = map[string]func(context.Context) error{"switch": func(ctx context.Context) (err error) {
		for range 15 { // on deploy, the executor may take a while to open its socket: that is not a backup failure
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
	debug.FreeOSMemory() // the contract has been read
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
	hour := clock.New(filepath.Join(c.Data, "clock.json"), time.Now)
	own := n.tasks(ctx, &wg, c, v, hour)
	s.Own = func() []reports.Finding { return append(own(), s.Backups.Findings(ctx)...) }
	wg.Go(func() {
		bootstrap.Every(ctx, n.log, "weekly backup", time.Hour, func(ctx context.Context) error {
			ok, err := hour.Trusted()
			return errors.Join(err, s.Backups.Automatic(ctx, ok))
		})
	})
	if c.MQTT != nil { // the certificate's names and IPs: the same ones used to reach the API
		m := maintenance.CertMQTT{Folder: c.MQTT.Folder, Now: time.Now}
		for _, h := range c.Hosts {
			if net.ParseIP(h) != nil {
				m.IPs = append(m.IPs, h)
			} else {
				m.Names = append(m.Names, h)
			}
		}
		wg.Go(func() {
			bootstrap.Every(ctx, n.log, "MQTT certificate", 12*time.Hour, func(context.Context) error { _, err := m.Review(); return err })
		})
	}
	if c.Archives != nil { // days 1 and 15: both databases (consistent copy), the first-run settings and the connectors' blocks (no secrets), encrypted with age
		r := maintenance.Backup{Destination: c.Archives.Destination, Recipients: c.Archives.Recipients, Now: func() time.Time { return time.Now().In(n.timezone) },
			Workshop: filepath.Join(c.Data, "archive-staging"), // private: the plain-text databases never sit next to the copies
			Days:     c.Archives.Days, GoodHour: hour.Trusted,  // pruning only with a trusted clock (audit 0.3)
			// what the databases point to: switch configuration backups and floor backgrounds (audit 0.3 D5)
			Folders: map[string]string{"backups": filepath.Join(c.Data, "backups"), "backgrounds": filepath.Join(c.Data, "backgrounds")},
			Prepare: func(d string) error {
				err := errors.Join(n.operations.Copy(ctx, filepath.Join(d, "operations.db")), n.series.Copy(ctx, filepath.Join(d, "series.db")))
				for _, a := range []string{server.SettingsFile, connector.BlocksFile} {
					if b, e := os.ReadFile(filepath.Join(cmp.Or(c.Settings, c.Data), a)); e == nil {
						err = errors.Join(err, os.WriteFile(filepath.Join(d, a), b, 0o600))
					}
				}
				return err
			}}
		wg.Go(func() {
			// every minute: a copy asked for (archives/request) doesn't wait an hour; otherwise it is a stat or two
			bootstrap.Every(ctx, n.log, "encrypted archive", time.Minute, func(ctx context.Context) error { _, err := r.Run(ctx); return err })
		})
	}
	if err := s.MoveSettings(ctx); err != nil { // 0.1 → 0.2: settings.json lived in data; without it, the collector doesn't see the answers
		n.log.Error("could not move settings.json to its folder", "error", err)
	}
	wg.Go(func() { // 0.2: once, as soon as the collector answers; afterwards it only checks that the file is there
		bootstrap.Every(ctx, n.log, "migrate the connectors' blocks", 30*time.Second, s.MigrateConnectors)
	})
	wg.Go(func() {
		bootstrap.Every(ctx, n.log, "executor PIN", 30*time.Second, func(ctx context.Context) error {
			return reviewPIN(ctx, exec, n.ses.HasAdmin, s.First)
		})
	})
	wg.Go(func() {
		bootstrap.Every(ctx, n.log, "live backups", 30*time.Second, func(ctx context.Context) error { s.Backups.Review(ctx); return nil })
	})
	wg.Go(func() {
		bootstrap.Every(ctx, n.log, "switch actions", 30*time.Second, func(context.Context) error { s.Actions.Refresh(); return nil })
	})
	wg.Go(func() { bootstrap.Every(ctx, n.log, "scheduled changes", 5*time.Second, s.Scheduler.Review) })
	wg.Go(func() { av.run() })
	wg.Go(func() {
		if err := bootstrap.Serve(ctx, internal, signing.Require(rKey, time.Now, v.Internal()), 30*time.Second); err != nil {
			n.log.Error("internal socket", "error", err)
			end()
		}
	})
	go func() { <-ctx.Done(); s.Finish() }()
	n.log.Info("listening", "listen", c.Listen, "version", bootstrap.Version)
	err = bootstrap.Serve(ctx, l, h, 0)
	end()
	wg.Wait()
	s.Actions.Wait()
	s.Blocks.Wait()
	return errors.Join(err, n.his.Empty(context.Background(), true))
}

// scheduler wires scheduled changes, panels and blocks to the rest.
func (n *core) scheduler(ctx context.Context, s *server.Server, center *events.Center, mark func(string), software *versions.Service) {
	s.Sets = panels.New(n.operations, n.bit)
	s.Sets.Notify = func(user string, walls []string, panel string, revision int) {
		center.PublishOnly("inventory", map[string]any{"object": "panel", "id": panel, "revision": revision}, append(walls, user)...)
	}
	s.Scheduler = scheduled.New(n.operations, n.bit, s.Actions, n.timezone, time.Now, clock.Synced, n.log)
	s.Scheduler.IsAdmin = n.ses.IsAdmin
	s.Scheduler.Notify = func(p scheduled.Scheduled) {
		x, err := s.Scheduled(p)
		if err != nil {
			n.log.Error("scheduledChange", "error", err)
			return
		}
		center.PublishWithoutWall("scheduledChange", x)
		mark("summary")
	}
	s.Actions.OnClose = s.Scheduler.Closed
	s.Blocks = blocks.New(ctx, n.operations, n.bit, s.Actions, time.Now, n.log)
	s.Blocks.Notify = func(c blocks.Change) {
		x, err := s.BlockChange(c)
		if err != nil {
			n.log.Error("block", "error", err)
			return
		}
		center.PublishWithoutWall("wifiBlock", x)
	}
	s.Blocks.List = func() {
		center.PublishWithoutWall("inventory", map[string]any{"object": "blocks", "id": "", "revision": 0})
	}
	s.Blocks.Timeline = func() { s.Change("line", "ewc") }
	s.Software = software
	software.Match, software.Name = s.Match, s.Online
	software.Change = func(device string) {
		s.Change("device", device)
		_, en := s.Online(device)
		s.Change("line", en)
	}
}

// recover picks up what was left in progress: scheduled changes first, since they hang from their action.
func recover(ctx context.Context, s *server.Server) error {
	return errors.Join(s.Scheduler.Recover(ctx), s.Actions.Recover(ctx), s.Blocks.Recover(ctx))
}

// deployment records in the audit log when a version different from the previous one starts (also when going back).
func (n *core) deployment() error {
	return recordDeployment(context.Background(), n.operations, n.bit, bootstrap.Version+" "+bootstrap.Commit)
}

func recordDeployment(ctx context.Context, op *db.Base, bit *auditlog.AuditLog, version string) error {
	return op.Tx(ctx, func(tx db.Querier) error {
		var before string
		err := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = 'version'").Scan(&before)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if before == version {
			return nil
		}
		if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO settings VALUES ('version', ?)", version); err != nil {
			return err
		}
		return bit.Record(ctx, tx, auditlog.AuditEntry{Who: "deployment", Since: "127.0.0.1", What: "deployment", Object: auditlog.Text("core"), Before: auditlog.Text(before), After: &version, OK: true})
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
	every("write history", 15*time.Second, func(ctx context.Context) error { return n.his.Empty(ctx, false) })
	every("summarize and prune", time.Hour, func(ctx context.Context) error {
		ok, err := hour.Trusted()
		if err == nil && !ok {
			n.log.Warn("not pruning yet: the clock is watched for a whole day (just installed, or the clock jumped) and this resumes on its own")
		}
		err = errors.Join(err, n.his.Keep(ctx, ok))
		if ok { // revisions too, with the same clock guard (audit 0.3)
			_, e := n.inv.PruneRevisions(ctx, time.Now().AddDate(0, 0, -series.LengthDays))
			err = errors.Join(err, e)
		}
		return err
	})
	every("expired sessions", time.Hour, n.ses.Prune)
	every("watch", 30*time.Second, func(context.Context) error { v.Watch(); return nil }) // what stopped arriving also changes states
	var failure atomic.Int64                                                              // first line that doesn't add up
	every("verify audit log", 24*time.Hour, func(ctx context.Context) error {
		x, err := n.bit.Verify(ctx)
		if err == nil && !x.Intact {
			failure.Store(*x.FirstFailure)
			err = fmt.Errorf("the audit log breaks at line %d", *x.FirstFailure)
		}
		return err
	})
	return func() (r []reports.Finding) {
		if f := failure.Load(); f > 0 {
			r = append(r, reports.Finding{Level: "problem", Rule: "auditLog", Object: "Audit log", What: fmt.Sprintf("The chain breaks at entry %d: someone altered it or the database was damaged", f), Review: "Compare it with the most recent copy",
				Texts: texts.Texts{"object": texts.T("finding.object.audit_log"), "what": texts.T("finding.audit_log.what", "line", f), "review": texts.T("finding.audit_log.review")}})
		}
		if i, err := os.Stat(n.operations.Path); err == nil && i.Size() > maxAuditLog {
			r = append(r, reports.Finding{Level: "info", Rule: "large_audit_log", Object: "Audit log", What: fmt.Sprintf("The operations database is %d MB", i.Size()>>20), Review: "The audit log is never trimmed: export it and decide what to archive",
				Texts: texts.Texts{"object": texts.T("finding.object.audit_log"), "what": texts.T("finding.large_audit_log.what", "mb", i.Size()>>20), "review": texts.T("finding.large_audit_log.review")}})
		}
		return append(r, notices(cmp.Or(c.Notices, "/notices"), n.timezone)...)
	}
}

const maxAuditLog = 100 << 20

// notifier batches the changes that force the front page to be recomputed: at most one per second.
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
		if len(what) == 1 { // the summary doesn't carry it
			return
		}
	}
	if r, err := a.s.Summary(a.ctx); err == nil {
		a.c.PublishFor("summary", r, server.WallSummary(r))
	} else if a.ctx.Err() == nil {
		a.log.Error("summary", "error", err)
	}
}

// traffic of a switch for the event; another switch's also carries its key.
func traffic(t time.Time, ps []reading.Port) map[string]any {
	l := []map[string]any{}
	for _, p := range ps {
		if p.InBps != nil && p.OutBps != nil {
			l = append(l, map[string]any{"port": p.Port, "inBps": *p.InBps, "outBps": *p.OutBps})
		}
	}
	return map[string]any{"when": t.UTC(), "ports": l}
}

func (a *notifier) notices() live.Notices {
	return live.Notices{
		State: func(id, state string, since time.Time) {
			a.c.Publish("state", map[string]any{"device": id, "state": state, "since": since})
		},
		Traffic: func(t time.Time, ps []reading.Port) { a.c.Publish("traffic", traffic(t, ps)) },
		TrafficOf: func(c string, t time.Time, ps []reading.Port) {
			x := traffic(t, ps)
			x["switch"] = c
			a.c.Publish("traffic", x)
		},
		Network: func(e series.Event) {
			typ := "wifi"
			if e.Type == "port" || e.Type == "speed" || e.Type == "poe" {
				typ = "port"
			}
			a.c.Publish(typ, a.s.NetworkEvent(e))
		},
		Change: a.mark,
		Source: func(f live.Source) {
			a.s.PublishSource(f)
		},
	}
}

// reviewPIN: with the admin account created and the executor without a PIN (for example, it didn't answer when the wizard finished), the
// wizard resumes with a new code to set it; otherwise the panel would be left without a PIN and without a wizard. If the executor doesn't answer, it is unknown.
func reviewPIN(ctx context.Context, e actions.Executor, hasAdmin func(context.Context) (bool, error), p *firstrun.First) error {
	noPIN := func() (bool, error) {
		c, end := context.WithTimeout(ctx, 10*time.Second) // under the first-run lock: don't hold it longer than needed
		defer end()
		var x map[string]bool
		if err := e.Request(c, "GET", "/health", nil, &x); err != nil {
			return false, err
		}
		return !x["pin"], nil
	}
	// All under the finish lock: a reading from before the wizard set the PIN and closed cannot reopen it.
	return p.Review(func() (bool, error) {
		if si, err := noPIN(); err != nil || !si {
			return false, err
		}
		if si, err := hasAdmin(ctx); err != nil || !si {
			return false, err
		}
		return noPIN() // once more, right before reopening
	})
}
