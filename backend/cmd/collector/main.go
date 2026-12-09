// recolector: lee los equipos (solo lectura) y entrega lo leído al núcleo. Un módulo por fuente, aislado.
//
//	recolector -config /etc/tonatiuh/recolector.json    atiende
//	recolector -config … -syslog-previo /var/log/red    trae el syslog que guardaba rsyslog; se puede repetir, con el servicio detenido
//
// Los bloques de lectura (0.2) los escribe el núcleo en ajustes/conectores.json; el recolector rearma en caliente solo el que cambió.
package main

import (
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/bambu"
	"tonatiuh/backend/internal/bootstrap"
	"tonatiuh/backend/internal/clock"
	"tonatiuh/backend/internal/collector"
	"tonatiuh/backend/internal/connector"
	"tonatiuh/backend/internal/logging"
	"tonatiuh/backend/internal/modules/cisco"
	"tonatiuh/backend/internal/modules/home"
	netmod "tonatiuh/backend/internal/modules/net"
	"tonatiuh/backend/internal/modules/tplink"
	"tonatiuh/backend/internal/mqtt"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/signing"
	"tonatiuh/backend/internal/snmp"
	"tonatiuh/backend/internal/syslogd"
)

// Un bloque ausente apaga su módulo.
type config struct {
	Socket  string `json:"socket"` // el propio
	Key     string `json:"llave"`  // archivo con la llave compartida con el núcleo
	Core    string `json:"nucleo"` // socket del núcleo
	Secrets string `json:"secretos"`
	Shadow  bool   `json:"sombra"` // todo al doble de intervalo, junto a la app anterior
	Store   string `json:"almacen"`
	Switch  *struct {
		Host string `json:"host"`
		Port uint16 `json:"puerto,omitempty"` // 0 = 161; otro solo para ensayar con un equipo simulado
	} `json:"switch"` // SW_USUARIO, SW_AUTH, SW_PRIV
	Switches []struct { // los demás, a lo más 8
		Key  string `json:"clave"`
		Host string `json:"host"`
		Port uint16 `json:"puerto,omitempty"`
	} `json:"switches"` // SW_<CLAVE>_USUARIO, SW_<CLAVE>_AUTH, SW_<CLAVE>_PRIV
	EWC *struct {
		URL         string `json:"url"`
		Fingerprint string `json:"huella"`
	} `json:"ewc"` // EWC_USUARIO, EWC_CONTRASENA
	Modem    string `json:"modem"`
	Probes   *bool  `json:"sondas"`   // de fábrica: sin decirlo, sí; false lo apaga
	Internet *bool  `json:"internet"` // igual
	Speed    *struct {
		URL string `json:"url"`
	} `json:"velocidad"`
	UPnP *struct {
		Description string `json:"descripcion"`
	} `json:"upnp"`
	Computer *struct {
		Broker string            `json:"broker"`
		Topic  string            `json:"tema"`
		MAC    string            `json:"mac"`
		Fields map[string]string `json:"campos"`
	} `json:"computadora"` // MQTT_USUARIO, MQTT_CONTRASENA
	Printer *struct {
		IP  string `json:"ip"`
		URL string `json:"url"`
	} `json:"impresora"`
	Tplink *struct {
		URL  string `json:"url"`
		Port string `json:"puerto"` // el del switch donde cuelga, si no se deduce (lo usa el núcleo)
	} `json:"tplink"` // TPLINK_USUARIO (opcional, «admin»), TPLINK_CONTRASENA
	Host *struct {
		Root string `json:"raiz"`  // donde está montado el / del host; sin bloque, «/»
		Disk string `json:"disco"` // qué sistema de archivos se mide; sin bloque, «/»
	} `json:"host"`
	Discovery *struct {
		Socket string `json:"socket"` // sin bloque, /run/descubridor/descubridor.sock
	} `json:"descubridor"`
	Settings string `json:"ajustes"` // ajustes.json del núcleo (primer arranque): si se dijo que no a velocidad
	Bambu    *struct {
		Server string `json:"servidor"`
	} `json:"bambu"` // BAMBU_UID, BAMBU_SERIE, BAMBU_TOKEN
	Go2rtc string `json:"go2rtc"` // unix:/run/video/go2rtc.sock, o http://…
	// Convivencia: equipo → rtsp://IP:puerto/flujo de un go2rtc que ya tiene esa cámara; sin ella, directo.
	CamerasSources map[string]string `json:"fuentesCamaras"`
	WSD            *struct {
		Folder string `json:"carpeta"` // donde el descubridor (en la red del servidor) deja lo que contestó la LAN
	} `json:"wsd"`
	Syslog *struct {
		Listen  string `json:"escucha"`
		Folder  string `json:"carpeta"`
		LimitMb int64  `json:"topeMb"` // 0: 2048; lo más viejo se borra al pasar de ahí (además de los 183 días)
	} `json:"syslog"`
}

func main() {
	log := logging.New(os.Stderr, slog.LevelInfo, "recolector")
	slog.SetDefault(log)
	rpath := flag.String("config", "/etc/tonatiuh/recolector.json", "configuración")
	previous := flag.String("syslog-previo", "", "importar el syslog que guardaba rsyslog en esta carpeta y salir")
	once := flag.Bool("tplink-una-vez", false, "entrar al TP-Link, leer, salir, decir cuántos clientes vio y si cerró la sesión, y salir")
	flag.Parse()
	if *once {
		if err := tplinkATime(*rpath, os.Stdout); err != nil {
			log.Error("tplink", "error", err)
			os.Exit(1)
		}
		return
	}
	if err := run(*rpath, *previous, log); err != nil {
		log.Error("el recolector terminó", "error", err)
		os.Exit(1)
	}
}

func run(rpath, previous string, log *slog.Logger) error {
	var c config
	if err := bootstrap.ReadConfig(rpath, &c); err != nil {
		return err
	}
	if previous != "" {
		return importSyslog(c, previous, log)
	}
	if c.Socket == "" || c.Core == "" || c.Store == "" {
		return errors.New("configuración incompleta: socket, nucleo y almacen son obligatorios")
	}
	key, err := signing.ReadKey(c.Key)
	if err != nil {
		return err
	}
	s := map[string]logging.Secret{} // de fábrica no hay secretos: los conectores que los piden dicen qué les falta
	if c.Secrets != "" {
		if s, err = bootstrap.Secrets(c.Secrets); err != nil {
			return err
		}
	}
	m := collector.New(log, c.Shadow, time.Now, collector.BySocket(signing.NewClient(c.Core, key)))
	if err := m.Save(filepath.Join(c.Store, "conectores-mayor.json")); err != nil { // Sobrevive a reinicios e instalaciones
		log.Warn("la entrega más grande guardada no se pudo leer: se vuelve a medir", "error", err)
	}
	v, err := newInRunning(log, rpath, s, m)
	if err != nil {
		return err
	}
	l, err := signing.Listen(c.Socket)
	if err != nil {
		return err
	}
	ctx, end := bootstrap.Context()
	defer end()
	var wg sync.WaitGroup
	wg.Go(func() { m.Run(ctx, nil) })
	wg.Go(func() { // el primero arma todo; luego, solo lo que cambió
		bootstrap.Every(ctx, log, "rearmar conectores", 2*time.Second, func(context.Context) error { v.review(); return nil })
	})
	if c.Syslog != nil {
		hour := clock.New(filepath.Join(c.Store, "reloj.json"), time.Now)
		wg.Go(func() {
			bootstrap.Every(ctx, log, "ordenar el syslog", 6*time.Hour, func(context.Context) error {
				ok, err := hour.Trusted()
				return errors.Join(err, syslogd.Sort(c.Syslog.Folder, time.Now(), c.Syslog.LimitMb<<20, ok))
			})
		})
	}
	log.Info("escuchando", "socket", c.Socket, "sombra", c.Shadow, "version", bootstrap.Version)
	err = bootstrap.Serve(ctx, l, signing.Require(key, time.Now, collector.Server(v.store, v.configEWC, v.fetchCover, v, wsdFolder(c))), 90*time.Second)
	end()
	wg.Wait()
	return err
}

func importSyslog(c config, folder string, log *slog.Logger) error {
	if c.Syslog == nil {
		return errors.New("falta el bloque syslog: no se sabe dónde dejarlo")
	}
	ctx, end := bootstrap.Context()
	defer end()
	n, skipped, err := syslogd.Import(ctx, folder, c.Syslog.Folder, time.Now())
	for _, s := range skipped {
		log.Warn("syslog sin importar", "cual", s)
	}
	log.Info("syslog importado", "mensajes", n)
	return err
}

func web(waitTime time.Duration) *http.Client {
	return &http.Client{Timeout: waitTime, Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, IdleConnTimeout: time.Minute, MaxIdleConns: 4},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// salidas: lo que el servidor del recolector necesita de algunos conectores, además de sus módulos.
type exits struct {
	ewc     *cisco.EWC
	cover   func(context.Context) ([]byte, error)
	notices []string // lo que quedó fuera de un conector que sí corre (un switch mal puesto)
}

// armador de un conector: presente dice si su bloque está en la configuración; armar hace sus módulos.
type builder struct {
	present func(config) bool
	build   func(*slog.Logger, config, map[string]logging.Secret, home.Store, *exits) ([]collector.Module, error)
}

// comparten: los que no arman módulo propio, y de quién usan el módulo y toman su estado.
var share = map[string]string{"dahua": "tapo", "onvif": "tapo", "rtsp": "tapo"}

// orden en que se arman (el de siempre: la paridad lo compara); son los de conectores.yaml.
var order = []string{"cisco-ios", "cisco-ewc", "sondas", "internet", "velocidad", "upnp", "pc", "agente", "ipp", "host", "bambu", "tapo", "dahua", "onvif", "rtsp", "syslog", "tplink", "descubrimiento"}

var factoryDefault = func(config) bool { return true } // 0.1: corren sin bloque

// velocidadDicho: lo que se contestó en el primer arranque sobre velocidad; dicho falso si todavía no se contesta.
func saidSpeed(c config) (yes, said bool) {
	var a struct{ Speed *bool }
	if b, err := os.ReadFile(c.Settings); err == nil && json.Unmarshal(b, &a) == nil && a.Speed != nil {
		return *a.Speed, true
	}
	return false, false
}

// velocidadSi: se arma salvo que se haya dicho que no (sin contestar todavía, se arma pero no mide).
func yesSpeed(c config) bool { yes, said := saidSpeed(c); return yes || !said }

var cameras = func(c config) bool { return c.Go2rtc != "" || len(c.CamerasSources) > 0 }

var builders = map[string]builder{
	"cisco-ios": {func(c config) bool { return c.Switch != nil || len(c.Switches) > 0 }, func(_ *slog.Logger, c config, s map[string]logging.Secret, _ home.Store, x2 *exits) ([]collector.Module, error) {
		sw, err := snmp.New(snmp.Config{Host: c.Switch.Host, Port: c.Switch.Port, User: s["SW_USUARIO"].Value(), Auth: s["SW_AUTH"], Priv: s["SW_PRIV"]})
		if err != nil {
			return nil, err
		}
		m := cisco.NewSwitch(sw, time.Now)
		m.Host = c.Switch.Host
		r := []collector.Module{readSwitch(reading.Main, m.Read)}
		keys, hosts := map[string]bool{}, map[string]bool{c.Switch.Host: true}
		for i, x := range c.Switches { // uno mal puesto queda fuera solo él, y se dice por qué
			outside := ""
			switch {
			case i >= 8:
				outside = "a lo más 8"
			case !reading.OtherSwitchKey(x.Key) || keys[x.Key]:
				outside = "la clave está repetida o no vale (minúsculas, cifras y guiones, hasta 24; ni la de otro equipo que se respalda)"
			case x.Host == "":
				outside = "no tiene host"
			case hosts[x.Host]:
				outside = "su host " + x.Host + " es el de otro switch"
			}
			if outside != "" {
				x2.notices = append(x2.notices, fmt.Sprintf("switch «%s» fuera: %s", x.Key, outside))
				continue
			}
			keys[x.Key], hosts[x.Host] = true, true
			r = append(r, readSwitch(x.Key, otherSwitch(x.Key, x.Host, x.Port, s)))
		}
		return r, nil
	}},
	"cisco-ewc": {func(c config) bool { return c.EWC != nil }, func(_ *slog.Logger, c config, s map[string]logging.Secret, _ home.Store, x *exits) ([]collector.Module, error) {
		ewc, err := cisco.NewEWC(c.EWC.URL, s["EWC_USUARIO"].Value(), s["EWC_CONTRASENA"], c.EWC.Fingerprint)
		if err != nil {
			return nil, err
		}
		x.ewc = ewc
		return []collector.Module{{Source: reading.WiFi, Every: time.Minute, Live: 30 * time.Second, Limit: 45 * time.Second, Read: ewc.Read},
			{Source: reading.Neighbors, Every: 15 * time.Minute, Limit: 45 * time.Second, Read: ewc.Neighbors}}, nil
	}},
	"sondas": {func(c config) bool { return c.Probes == nil || *c.Probes }, func(*slog.Logger, config, map[string]logging.Secret, home.Store, *exits) ([]collector.Module, error) {
		return []collector.Module{{Source: reading.Probes, Every: 30 * time.Second, Limit: 28 * time.Second, Read: netmod.Probes{Eco: netmod.Eco, Touch: netmod.Touch}.Read}}, nil
	}},
	"internet": {func(c config) bool { return c.Internet == nil || *c.Internet }, func(_ *slog.Logger, c config, _ map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
		return []collector.Module{{Source: reading.Internet, Every: time.Minute, Limit: 30 * time.Second, Read: (&netmod.Internet{Modem: c.Modem, Touch: netmod.Touch}).Read}}, nil
	}},
	"velocidad": {func(c config) bool { return c.Speed != nil || yesSpeed(c) }, func(_ *slog.Logger, c config, _ map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
		every, real := 4*time.Hour, 4*time.Hour
		if c.Shadow { // la app anterior ya mide cada 4 h: una al día basta para ver que funciona (el motor dobla el ritmo)
			every, real = 12*time.Hour, 24*time.Hour
		}
		v := netmod.Speed{URL: "https://speed.cloudflare.com", H: web(30 * time.Second), Brand: filepath.Join(c.Store, "velocidad")}
		if c.Speed != nil {
			v.URL = cmp.Or(c.Speed.URL, v.URL)
		}
		read := func(ctx context.Context, or reading.Orders) (any, error) {
			// Sin bloque, solo mide si el primer arranque dijo que sí: antes nadie sale a internet. Decir que no la apaga en caliente
			// (enMarcha rearma velocidad cuando cambia lo contestado).
			if yes, _ := saidSpeed(c); c.Speed == nil && !yes {
				return nil, nil
			}
			return v.Read(ctx, or)
		}
		return []collector.Module{{Source: reading.Speed, Every: every, Limit: time.Minute, Delay: max(10*time.Minute, v.Missing(real, time.Now())), Read: read}}, nil
	}},
	"upnp": {func(c config) bool { return c.UPnP != nil }, func(_ *slog.Logger, c config, _ map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
		return []collector.Module{{Source: reading.Usage, Every: time.Minute, Limit: 20 * time.Second, Read: netmod.NewUsage(c.Modem, c.UPnP.Description, web(8*time.Second), time.Now).Read}}, nil
	}},
	"pc": {func(c config) bool { return c.Computer != nil }, func(_ *slog.Logger, c config, s map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
		x := c.Computer
		return []collector.Module{{Source: reading.PC, Every: time.Minute, Run: home.Computer{MQTT: mqtt.Options{Dir: x.Broker, ClientID: "tonatiuh", User: s["MQTT_USUARIO"].Value(), Password: s["MQTT_CONTRASENA"]},
			Topic: x.Topic, MAC: reading.MAC(x.MAC), Fields: x.Fields, Every: 30 * time.Second, Now: time.Now}.Run}}, nil
	}},
	"ipp": {func(c config) bool { return c.Printer != nil }, func(_ *slog.Logger, c config, _ map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
		x := c.Printer
		return []collector.Module{{Source: reading.Printer, Every: 5 * time.Minute, Limit: 20 * time.Second, Read: home.Printer{URL: x.URL, IP: x.IP, H: web(15 * time.Second)}.Read}}, nil
	}},
	"tplink": {func(c config) bool { return c.Tplink != nil }, func(log *slog.Logger, c config, s map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
		t := newTplink(log, c, s)
		return []collector.Module{{Source: reading.Tplink, Every: 15 * time.Minute, Limit: time.Minute, Read: t.Read}}, nil // entra, lee y sale; 96 veces al día
	}},
	"host": {factoryDefault, func(_ *slog.Logger, c config, _ map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
		h := &home.Host{Root: "/", Disk: "/"}
		if c.Host != nil {
			h.Root, h.Disk = cmp.Or(c.Host.Root, "/"), cmp.Or(c.Host.Disk, "/")
		}
		return []collector.Module{{Source: reading.Host, Every: time.Minute, Limit: 20 * time.Second, Read: h.Read}}, nil
	}},
	"descubrimiento": {factoryDefault, func(_ *slog.Logger, c config, _ map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
		sock := "/run/descubridor/descubridor.sock"
		if c.Discovery != nil {
			sock = cmp.Or(c.Discovery.Socket, sock)
		}
		return []collector.Module{{Source: reading.ObservedSet, Every: time.Minute, Limit: 10 * time.Second, Read: observed(sock)}}, nil
	}},
	"bambu": {func(c config) bool { return c.Bambu != nil }, func(log *slog.Logger, c config, s map[string]logging.Secret, _ home.Store, x *exits) ([]collector.Module, error) {
		account, err := bambu.NewAccount(c.Bambu.Server, filepath.Join(c.Store, "bambu-cliente"), s)
		if err != nil {
			return nil, err
		}
		m := bambu.NewModule(account, time.Now)
		x.cover = (&bambu.Covers{Module: m, H: web(15 * time.Second), Log: log}).Fetch
		return []collector.Module{{Source: reading.Bambu, Every: time.Minute, MaxWait: 5 * time.Minute, Run: m.Run}}, nil
	}},
	// tapo y dahua son el mismo módulo (go2rtc según el tipo de flujo del inventario): lo arma tapo y dahua lo comparte.
	// Con bloques (0.2), enMarcha le da a tapo las fuentesCamaras de todos los conectores de cámaras (camarasDe).
	"tapo": {cameras, func(_ *slog.Logger, c config, _ map[string]logging.Secret, store home.Store, _ *exits) ([]collector.Module, error) {
		cam, err := home.NewCameras(c.Go2rtc, store, c.CamerasSources, web(10*time.Second), netmod.Touch)
		if err != nil {
			return nil, err
		}
		return []collector.Module{{Source: reading.Cameras, Every: time.Minute, Limit: 30 * time.Second, Read: cam.Read},
			{Source: reading.Cameras, Every: time.Minute, Run: cam.Watch}}, nil
	}},
	"dahua": {cameras, nil},
	"onvif": {cameras, nil},
	"rtsp":  {cameras, nil},
	// Los agentes publican en 8883 con TLS; el recolector lee del mismo broker con la cuenta de la PC, con otro ClienteID.
	"agente": {func(c config) bool { return c.Computer != nil }, func(_ *slog.Logger, c config, s map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
		return []collector.Module{{Source: reading.Agents, Every: time.Minute, Run: home.Agents{MQTT: mqtt.Options{Dir: c.Computer.Broker, ClientID: "tonatiuh-agentes", User: s["MQTT_USUARIO"].Value(), Password: s["MQTT_CONTRASENA"]}, Now: time.Now}.Run}}, nil
	}},
	"syslog": {func(c config) bool { return c.Syslog != nil }, func(_ *slog.Logger, c config, _ map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
		rec := &syslogd.Receiver{Listen: c.Syslog.Listen, Folder: c.Syslog.Folder, Now: time.Now}
		return []collector.Module{{Source: reading.Syslog, Every: time.Minute, Run: rec.Run}}, nil
	}},
}

// leerSwitch: el mismo ritmo para todos los switches; cada uno con su fuente.
func readSwitch(keyName string, read func(context.Context, reading.Orders) (any, error)) collector.Module {
	return collector.Module{Source: reading.SwitchSource(keyName), Every: time.Minute, Live: 10 * time.Second, Limit: 45 * time.Second, Read: read}
}

// otroSwitch: su lectura, o, si no se puede armar (le faltan sus secretos), una que dice qué falta: así su fuente se ve caída con su
// motivo y el principal sigue leyéndose.
func otherSwitch(keyName, host string, port uint16, s map[string]logging.Secret) func(context.Context, reading.Orders) (any, error) {
	p := "SW_" + strings.ToUpper(strings.ReplaceAll(keyName, "-", "_")) + "_"
	sw, err := snmp.New(snmp.Config{Host: host, Port: port, User: s[p+"USUARIO"].Value(), Auth: s[p+"AUTH"], Priv: s[p+"PRIV"]})
	if err == nil {
		m := cisco.NewSwitch(sw, time.Now)
		m.Host = host
		return m.Read
	}
	var missing []string
	for _, n := range []string{"USUARIO", "AUTH", "PRIV"} {
		if s[p+n].Value() == "" {
			missing = append(missing, p+n)
		}
	}
	if len(missing) > 0 {
		err = errors.New(lacking(missing))
	}
	return func(context.Context, reading.Orders) (any, error) { return nil, err }
}

// modulos arma cada conector por su cuenta: uno sin su bloque queda apagado, y uno a medias o que no se puede armar queda incompleto sin
// tumbar a los demás (antes, cualquiera de esos detenía al recolector entero).
func modules(log *slog.Logger, c config, s map[string]logging.Secret, store home.Store) (r []collector.Module, ewc *cisco.EWC, cover func(context.Context) ([]byte, error), states []collector.ConnectorState) {
	var x exits
	byID := map[string]collector.ConnectorState{}
	for _, id := range order {
		mods, e := buildOne(log, id, c, s, store, &x, byID)
		r = append(r, mods...)
		byID[id] = e
		states = append(states, e)
	}
	return r, x.ewc, x.cover, states
}

// armarUno: los módulos y el estado de un conector con esa configuración. previo: los estados ya armados (el que comparte módulo
// toma el de quien lo arma). Fallo: lo que no dejó armarlo con todo lo requerido puesto.
func buildOne(log *slog.Logger, id string, c config, s map[string]logging.Secret, store home.Store, x *exits, previous map[string]collector.ConnectorState) (r []collector.Module, e collector.ConnectorState) {
	var mp map[string]any
	j, _ := json.Marshal(c)
	_ = json.Unmarshal(j, &mp)
	there := map[string]bool{}
	for k, v := range s {
		there[k] = v.Value() != ""
	}
	f, _ := connector.De(id)
	a := builders[id]
	e = collector.ConnectorState{ID: id, State: "apagado", Missing: []string{}}
	switch {
	case !a.present(c):
	case len(f.Missing(mp, there)) > 0:
		e.State, e.Missing = "incompleto", f.Missing(mp, there)
		e.Error = lacking(e.Missing)
	case a.build == nil: // comparte el módulo de otro: tiene su estado
		e.State, e.Error = previous[share[id]].State, previous[share[id]].Error
	default:
		x.notices = nil
		mods, err := buildSafe(a, log, c, s, store, x)
		if err != nil {
			e.State, e.Error, e.Failed = "incompleto", err.Error(), err.Error()
			break
		}
		e.State, e.Error = "corre", strings.Join(x.notices, "; ")
		for _, m := range mods {
			m.Connector, m.ReadingKb, m.Min = id, f.Limit.ReadingKb, time.Duration(f.Limit.MinS)*time.Second
			r = append(r, m)
		}
	}
	if e.Error != "" {
		log.Warn("conector sin correr", "conector", id, "error", e.Error)
	}
	return r, e
}

// faltan «a», «a y b», «a, b y c».
func lacking(l []string) string {
	if len(l) == 1 {
		return "falta " + l[0]
	}
	return "faltan " + strings.Join(l[:len(l)-1], ", ") + " y " + l[len(l)-1]
}

func wsdFolder(c config) string {
	if c.WSD == nil {
		return ""
	}
	return c.WSD.Folder
}

// nuevoTplink: el módulo, con su marca en el almacén (bloqueo, contraseña mala y sesión sin cerrar sobreviven al reinicio).
func newTplink(log *slog.Logger, c config, s map[string]logging.Secret) *tplink.TPLink {
	return &tplink.TPLink{URL: c.Tplink.URL, Port: c.Tplink.Port, Brand: filepath.Join(c.Store, "tplink-bloqueo"), User: s["TPLINK_USUARIO"].Value(),
		Password: s["TPLINK_CONTRASENA"], H: web(20 * time.Second), Now: time.Now, Log: log}
}

// tplinkUnaVez (recolector -tplink-una-vez): una sola vuelta del TP-Link para el ensayo supervisado con el aparato real.
func tplinkATime(rpath string, w io.Writer) error {
	var c config
	if err := bootstrap.ReadConfig(rpath, &c); err != nil {
		return err
	}
	if c.Tplink == nil || c.Tplink.URL == "" || c.Store == "" {
		return errors.New("tplink-una-vez: faltan tplink.url o almacen en la configuración")
	}
	s, err := bootstrap.Secrets(c.Secrets)
	if err != nil {
		return err
	}
	ctx, end := context.WithTimeout(context.Background(), time.Minute)
	defer end()
	return newTplink(slog.Default(), c, s).Once(ctx, w)
}

// observados: lo que el descubridor (en la red del host) dejó en su socket.
func observed(sock string) func(context.Context, reading.Orders) (any, error) {
	h := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", sock)
	}}}
	return func(ctx context.Context, _ reading.Orders) (any, error) {
		q, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://descubridor/observados", nil)
		if err != nil {
			return nil, err
		}
		w, err := h.Do(q)
		if err != nil {
			return nil, fmt.Errorf("el descubridor no contesta: %w", err)
		}
		defer w.Body.Close()
		if w.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("el descubridor dijo %d", w.StatusCode)
		}
		var x reading.ObservedData
		if err := json.NewDecoder(io.LimitReader(w.Body, 4<<20)).Decode(&x); err != nil {
			return nil, err
		}
		return x, nil
	}
}

// armarSeguro: un pánico al armar es un fallo de ese conector, no del recolector.
func buildSafe(a builder, log *slog.Logger, c config, s map[string]logging.Secret, store home.Store, x *exits) (mods []collector.Module, err error) {
	defer func() {
		if p := recover(); p != nil {
			mods, err = nil, fmt.Errorf("error interno al armar: %v", p)
		}
	}()
	return a.build(log, c, s, store, x)
}
