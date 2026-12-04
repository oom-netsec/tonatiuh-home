// recolector: lee los equipos (solo lectura) y entrega lo leído al núcleo. Un módulo por fuente, aislado.
//
//	recolector -config /etc/tonatiuh/recolector.json    atiende
//	recolector -config … -syslog-previo /var/log/red    trae el syslog que guardaba rsyslog; se puede repetir, con el servicio detenido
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
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/arranque"
	"tonatiuh/backend/internal/bambu"
	"tonatiuh/backend/internal/conector"
	"tonatiuh/backend/internal/firma"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/modulos/casa"
	"tonatiuh/backend/internal/modulos/cisco"
	"tonatiuh/backend/internal/modulos/red"
	"tonatiuh/backend/internal/modulos/tplink"
	"tonatiuh/backend/internal/mqtt"
	"tonatiuh/backend/internal/recolector"
	"tonatiuh/backend/internal/registro"
	"tonatiuh/backend/internal/reloj"
	"tonatiuh/backend/internal/snmp"
	"tonatiuh/backend/internal/syslogred"
	"tonatiuh/backend/internal/wsd"
)

// Un bloque ausente apaga su módulo.
type config struct {
	Socket   string `json:"socket"` // el propio
	Llave    string `json:"llave"`  // archivo con la llave compartida con el núcleo
	Nucleo   string `json:"nucleo"` // socket del núcleo
	Secretos string `json:"secretos"`
	Sombra   bool   `json:"sombra"` // todo al doble de intervalo, junto a la app anterior
	Almacen  string `json:"almacen"`
	Switch   *struct {
		Host   string `json:"host"`
		Puerto uint16 `json:"puerto,omitempty"` // 0 = 161; otro solo para ensayar con un equipo simulado
	} `json:"switch"` // SW_USUARIO, SW_AUTH, SW_PRIV
	Switches []struct { // los demás (contrato 1.12), a lo más 8
		Clave  string `json:"clave"`
		Host   string `json:"host"`
		Puerto uint16 `json:"puerto,omitempty"`
	} `json:"switches"` // SW_<CLAVE>_USUARIO, SW_<CLAVE>_AUTH, SW_<CLAVE>_PRIV
	EWC *struct {
		URL    string `json:"url"`
		Huella string `json:"huella"`
	} `json:"ewc"` // EWC_USUARIO, EWC_CONTRASENA
	Modem     string `json:"modem"`
	Sondas    *bool  `json:"sondas"`   // de fábrica: sin decirlo, sí; false lo apaga
	Internet  *bool  `json:"internet"` // igual
	Velocidad *struct {
		URL string `json:"url"`
	} `json:"velocidad"`
	UPnP *struct {
		Descripcion string `json:"descripcion"`
	} `json:"upnp"`
	Computadora *struct {
		Broker string            `json:"broker"`
		Tema   string            `json:"tema"`
		MAC    string            `json:"mac"`
		Campos map[string]string `json:"campos"`
	} `json:"computadora"` // MQTT_USUARIO, MQTT_CONTRASENA
	Impresora *struct {
		IP  string `json:"ip"`
		URL string `json:"url"`
	} `json:"impresora"`
	Tplink *struct {
		URL    string `json:"url"`
		Puerto string `json:"puerto"` // el del switch donde cuelga, si no se deduce (lo usa el núcleo)
	} `json:"tplink"` // TPLINK_USUARIO (opcional, «admin»), TPLINK_CONTRASENA (1.17)
	Host *struct {
		Raiz  string `json:"raiz"`  // donde está montado el / del host; sin bloque, «/»
		Disco string `json:"disco"` // qué sistema de archivos se mide; sin bloque, «/»
	} `json:"host"`
	Descubridor *struct {
		Socket string `json:"socket"` // sin bloque, /run/descubridor/descubridor.sock
	} `json:"descubridor"`
	Ajustes string `json:"ajustes"` // ajustes.json del núcleo (primer arranque): si se dijo que no a velocidad
	Bambu   *struct {
		Servidor string `json:"servidor"`
	} `json:"bambu"` // BAMBU_UID, BAMBU_SERIE, BAMBU_TOKEN
	Go2rtc string `json:"go2rtc"` // unix:/run/video/go2rtc.sock, o http://…
	// Convivencia: equipo → rtsp://IP:puerto/flujo de un go2rtc que ya tiene esa cámara; sin ella, directo.
	FuentesCamaras map[string]string `json:"fuentesCamaras"`
	WSD            *struct {
		Carpeta string `json:"carpeta"` // donde «recolector -wsd» (en la red de la Pi) deja lo que contestó la LAN (1.13)
	} `json:"wsd"`
	Syslog *struct {
		Escucha string `json:"escucha"`
		Carpeta string `json:"carpeta"`
		TopeMb  int64  `json:"topeMb"` // 0: 2048; lo más viejo se borra al pasar de ahí (además de los 183 días)
	} `json:"syslog"`
}

func main() {
	log := registro.Nuevo(os.Stderr, slog.LevelInfo, "recolector")
	slog.SetDefault(log)
	ruta := flag.String("config", "/etc/tonatiuh/recolector.json", "configuración")
	previo := flag.String("syslog-previo", "", "importar el syslog que guardaba rsyslog en esta carpeta y salir")
	carpetaWSD := flag.String("wsd", "", "preguntar en la LAN qué cámaras ONVIF hay, dejarlo en esta carpeta y salir")
	lan := flag.String("lan", "", "con -wsd: la red de la casa (varias, con coma)")
	puertoWSD := flag.Int("puerto", 0, "con -wsd: el puerto UDP fijo de donde sale el Probe y adonde llegan las respuestas")
	unaVez := flag.Bool("tplink-una-vez", false, "entrar al TP-Link, leer, salir, decir cuántos clientes vio y si cerró la sesión, y salir")
	flag.Parse()
	if *unaVez {
		if err := tplinkUnaVez(*ruta, os.Stdout); err != nil {
			log.Error("tplink", "error", err)
			os.Exit(1)
		}
		return
	}
	if *carpetaWSD != "" {
		if err := preguntarLAN(*carpetaWSD, *lan, *puertoWSD, nil); err != nil {
			log.Error("wsd", "error", err)
			os.Exit(1)
		}
		return
	}
	if err := correr(*ruta, *previo, log); err != nil {
		log.Error("el recolector terminó", "error", err)
		os.Exit(1)
	}
}

func correr(ruta, previo string, log *slog.Logger) error {
	var c config
	if err := arranque.LeerConfig(ruta, &c); err != nil {
		return err
	}
	if previo != "" {
		return importarSyslog(c, previo, log)
	}
	if c.Socket == "" || c.Nucleo == "" || c.Almacen == "" {
		return errors.New("configuración incompleta: socket, nucleo y almacen son obligatorios")
	}
	llave, err := firma.LeerLlave(c.Llave)
	if err != nil {
		return err
	}
	s := map[string]registro.Secreto{} // de fábrica no hay secretos: los conectores que los piden dicen qué les falta
	if c.Secretos != "" {
		if s, err = arranque.Secretos(c.Secretos); err != nil {
			return err
		}
	}
	almacen := casa.Almacen{Carpeta: c.Almacen}
	mods, ewc, portada, estados := modulos(log, c, s, almacen)
	l, err := firma.Escuchar(c.Socket)
	if err != nil {
		return err
	}
	ctx, fin := arranque.Contexto()
	defer fin()
	var leer func(context.Context) ([]byte, error)
	if ewc != nil {
		leer = ewc.Config
	}
	m := recolector.Nuevo(log, c.Sombra, time.Now, recolector.PorSocket(firma.NuevoCliente(c.Nucleo, llave)))
	if err := m.Guardar(filepath.Join(c.Almacen, "conectores-mayor.json")); err != nil { // 1.20: sobrevive a reinicios e instalaciones
		log.Warn("la entrega más grande guardada no se pudo leer: se vuelve a medir", "error", err)
	}
	var wg sync.WaitGroup
	wg.Go(func() { m.Correr(ctx, mods) })
	if c.Syslog != nil {
		hora := reloj.Nueva(filepath.Join(c.Almacen, "reloj.json"), time.Now)
		wg.Go(func() {
			arranque.Cada(ctx, log, "ordenar el syslog", 6*time.Hour, func(context.Context) error {
				ok, err := hora.Confiable()
				return errors.Join(err, syslogred.Ordenar(c.Syslog.Carpeta, time.Now(), c.Syslog.TopeMb<<20, ok))
			})
		})
	}
	log.Info("escuchando", "socket", c.Socket, "modulos", len(mods), "sombra", c.Sombra, "version", arranque.Version)
	err = arranque.Servir(ctx, l, firma.Exigir(llave, time.Now, recolector.Servidor(almacen, leer, portada, func() []recolector.EstadoConector {
		r := make([]recolector.EstadoConector, len(estados))
		for i, e := range estados {
			r[i] = e
			if k, ok := m.MayorKb(e.ID); ok {
				d, _ := m.MayorDesde(e.ID)
				r[i].MayorKb, r[i].MayorKbDesde = &k, &d
			}
		}
		return r
	}, carpetaWSD(c))), 90*time.Second)
	fin()
	wg.Wait()
	return err
}

func importarSyslog(c config, carpeta string, log *slog.Logger) error {
	if c.Syslog == nil {
		return errors.New("falta el bloque syslog: no se sabe dónde dejarlo")
	}
	ctx, fin := arranque.Contexto()
	defer fin()
	n, saltados, err := syslogred.Importar(ctx, carpeta, c.Syslog.Carpeta, time.Now())
	for _, s := range saltados {
		log.Warn("syslog sin importar", "cual", s)
	}
	log.Info("syslog importado", "mensajes", n)
	return err
}

func web(espera time.Duration) *http.Client {
	return &http.Client{Timeout: espera, Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, IdleConnTimeout: time.Minute, MaxIdleConns: 4},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// salidas: lo que el servidor del recolector necesita de algunos conectores, además de sus módulos.
type salidas struct {
	ewc     *cisco.EWC
	portada func(context.Context) ([]byte, error)
	avisos  []string // lo que quedó fuera de un conector que sí corre (un switch mal puesto)
}

// armador de un conector: presente dice si su bloque está en la configuración; armar hace sus módulos.
type armador struct {
	presente func(config) bool
	armar    func(*slog.Logger, config, map[string]registro.Secreto, casa.Almacen, *salidas) ([]recolector.Modulo, error)
}

// comparten: los que no arman módulo propio, y de quién usan el módulo y toman su estado.
var comparten = map[string]string{"dahua": "tapo", "onvif": "tapo", "rtsp": "tapo"}

// orden en que se arman (el de siempre: la paridad lo compara); son los de conectores.yaml.
var orden = []string{"cisco-ios", "cisco-ewc", "sondas", "internet", "velocidad", "upnp", "pc", "agente", "ipp", "host", "bambu", "tapo", "dahua", "onvif", "rtsp", "syslog", "tplink", "descubrimiento"}

var deFabrica = func(config) bool { return true } // 0.1: corren sin bloque

// velocidadDicho: lo que se contestó en el primer arranque sobre velocidad; dicho falso si todavía no se contesta.
func velocidadDicho(c config) (si, dicho bool) {
	var a struct{ Velocidad *bool }
	if b, err := os.ReadFile(c.Ajustes); err == nil && json.Unmarshal(b, &a) == nil && a.Velocidad != nil {
		return *a.Velocidad, true
	}
	return false, false
}

// velocidadSi: se arma salvo que se haya dicho que no (sin contestar todavía, se arma pero no mide).
func velocidadSi(c config) bool { si, dicho := velocidadDicho(c); return si || !dicho }

var camaras = func(c config) bool { return c.Go2rtc != "" || len(c.FuentesCamaras) > 0 }

var armadores = map[string]armador{
	"cisco-ios": {func(c config) bool { return c.Switch != nil || len(c.Switches) > 0 }, func(_ *slog.Logger, c config, s map[string]registro.Secreto, _ casa.Almacen, x2 *salidas) ([]recolector.Modulo, error) {
		sw, err := snmp.Nuevo(snmp.Config{Host: c.Switch.Host, Puerto: c.Switch.Puerto, Usuario: s["SW_USUARIO"].Valor(), Auth: s["SW_AUTH"], Priv: s["SW_PRIV"]})
		if err != nil {
			return nil, err
		}
		m := cisco.NuevoSwitch(sw, time.Now)
		m.Host = c.Switch.Host
		r := []recolector.Modulo{leerSwitch(lectura.Principal, m.Leer)}
		claves, hosts := map[string]bool{}, map[string]bool{c.Switch.Host: true}
		for i, x := range c.Switches { // uno mal puesto queda fuera solo él, y se dice por qué
			fuera := ""
			switch {
			case i >= 8:
				fuera = "a lo más 8"
			case !lectura.ClaveOtroSwitch(x.Clave) || claves[x.Clave]:
				fuera = "la clave está repetida o no vale (minúsculas, cifras y guiones, hasta 24; ni la de otro equipo que se respalda)"
			case x.Host == "":
				fuera = "no tiene host"
			case hosts[x.Host]:
				fuera = "su host " + x.Host + " es el de otro switch"
			}
			if fuera != "" {
				x2.avisos = append(x2.avisos, fmt.Sprintf("switch «%s» fuera: %s", x.Clave, fuera))
				continue
			}
			claves[x.Clave], hosts[x.Host] = true, true
			r = append(r, leerSwitch(x.Clave, otroSwitch(x.Clave, x.Host, x.Puerto, s)))
		}
		return r, nil
	}},
	"cisco-ewc": {func(c config) bool { return c.EWC != nil }, func(_ *slog.Logger, c config, s map[string]registro.Secreto, _ casa.Almacen, x *salidas) ([]recolector.Modulo, error) {
		ewc, err := cisco.NuevoEWC(c.EWC.URL, s["EWC_USUARIO"].Valor(), s["EWC_CONTRASENA"], c.EWC.Huella)
		if err != nil {
			return nil, err
		}
		x.ewc = ewc
		return []recolector.Modulo{{Fuente: lectura.WiFi, Cada: time.Minute, EnVivo: 30 * time.Second, Tope: 45 * time.Second, Leer: ewc.Leer},
			{Fuente: lectura.Vecinos, Cada: 15 * time.Minute, Tope: 45 * time.Second, Leer: ewc.Vecinos}}, nil
	}},
	"sondas": {func(c config) bool { return c.Sondas == nil || *c.Sondas }, func(*slog.Logger, config, map[string]registro.Secreto, casa.Almacen, *salidas) ([]recolector.Modulo, error) {
		return []recolector.Modulo{{Fuente: lectura.Sondas, Cada: 30 * time.Second, Tope: 28 * time.Second, Leer: red.Sondas{Eco: red.Eco, Tocar: red.Tocar}.Leer}}, nil
	}},
	"internet": {func(c config) bool { return c.Internet == nil || *c.Internet }, func(_ *slog.Logger, c config, _ map[string]registro.Secreto, _ casa.Almacen, _ *salidas) ([]recolector.Modulo, error) {
		return []recolector.Modulo{{Fuente: lectura.Internet, Cada: time.Minute, Tope: 30 * time.Second, Leer: (&red.Internet{Modem: c.Modem, Tocar: red.Tocar}).Leer}}, nil
	}},
	"velocidad": {func(c config) bool { return c.Velocidad != nil || velocidadSi(c) }, func(_ *slog.Logger, c config, _ map[string]registro.Secreto, _ casa.Almacen, _ *salidas) ([]recolector.Modulo, error) {
		cada, real := 4*time.Hour, 4*time.Hour
		if c.Sombra { // la app anterior ya mide cada 4 h: una al día basta para ver que funciona (el motor dobla el ritmo)
			cada, real = 12*time.Hour, 24*time.Hour
		}
		v := red.Velocidad{URL: "https://speed.cloudflare.com", H: web(30 * time.Second), Marca: filepath.Join(c.Almacen, "velocidad")}
		if c.Velocidad != nil {
			v.URL = cmp.Or(c.Velocidad.URL, v.URL)
		}
		leer := func(ctx context.Context, o lectura.Ordenes) (any, error) {
			// Sin bloque, solo mide si el primer arranque dijo que sí: antes nadie sale a internet. Se relee en cada vuelta, así que
			// decir que sí no pide reiniciar.
			// shortcut: si se dice que no con el recolector corriendo, no mide pero sigue «corre» hasta el siguiente arranque
			if si, _ := velocidadDicho(c); c.Velocidad == nil && !si {
				return nil, nil
			}
			return v.Leer(ctx, o)
		}
		return []recolector.Modulo{{Fuente: lectura.Velocidad, Cada: cada, Tope: time.Minute, Retraso: max(10*time.Minute, v.Falta(real, time.Now())), Leer: leer}}, nil
	}},
	"upnp": {func(c config) bool { return c.UPnP != nil }, func(_ *slog.Logger, c config, _ map[string]registro.Secreto, _ casa.Almacen, _ *salidas) ([]recolector.Modulo, error) {
		return []recolector.Modulo{{Fuente: lectura.Consumo, Cada: time.Minute, Tope: 20 * time.Second, Leer: red.NuevoConsumo(c.Modem, c.UPnP.Descripcion, web(8*time.Second), time.Now).Leer}}, nil
	}},
	"pc": {func(c config) bool { return c.Computadora != nil }, func(_ *slog.Logger, c config, s map[string]registro.Secreto, _ casa.Almacen, _ *salidas) ([]recolector.Modulo, error) {
		x := c.Computadora
		return []recolector.Modulo{{Fuente: lectura.PC, Cada: time.Minute, Correr: casa.Computadora{MQTT: mqtt.Opciones{Dir: x.Broker, ClienteID: "tonatiuh", Usuario: s["MQTT_USUARIO"].Valor(), Contrasena: s["MQTT_CONTRASENA"]},
			Tema: x.Tema, MAC: lectura.MAC(x.MAC), Campos: x.Campos, Cada: 30 * time.Second, Ahora: time.Now}.Correr}}, nil
	}},
	"ipp": {func(c config) bool { return c.Impresora != nil }, func(_ *slog.Logger, c config, _ map[string]registro.Secreto, _ casa.Almacen, _ *salidas) ([]recolector.Modulo, error) {
		x := c.Impresora
		return []recolector.Modulo{{Fuente: lectura.Impresora, Cada: 5 * time.Minute, Tope: 20 * time.Second, Leer: casa.Impresora{URL: x.URL, IP: x.IP, H: web(15 * time.Second)}.Leer}}, nil
	}},
	"tplink": {func(c config) bool { return c.Tplink != nil }, func(log *slog.Logger, c config, s map[string]registro.Secreto, _ casa.Almacen, _ *salidas) ([]recolector.Modulo, error) {
		t := nuevoTplink(log, c, s)
		return []recolector.Modulo{{Fuente: lectura.Tplink, Cada: 15 * time.Minute, Tope: time.Minute, Leer: t.Leer}}, nil // entra, lee y sale; 96 veces al día
	}},
	"host": {deFabrica, func(_ *slog.Logger, c config, _ map[string]registro.Secreto, _ casa.Almacen, _ *salidas) ([]recolector.Modulo, error) {
		h := &casa.Host{Raiz: "/", Disco: "/"}
		if c.Host != nil {
			h.Raiz, h.Disco = cmp.Or(c.Host.Raiz, "/"), cmp.Or(c.Host.Disco, "/")
		}
		return []recolector.Modulo{{Fuente: lectura.Host, Cada: time.Minute, Tope: 20 * time.Second, Leer: h.Leer}}, nil
	}},
	"descubrimiento": {deFabrica, func(_ *slog.Logger, c config, _ map[string]registro.Secreto, _ casa.Almacen, _ *salidas) ([]recolector.Modulo, error) {
		sock := "/run/descubridor/descubridor.sock"
		if c.Descubridor != nil {
			sock = cmp.Or(c.Descubridor.Socket, sock)
		}
		return []recolector.Modulo{{Fuente: lectura.Observados, Cada: time.Minute, Tope: 10 * time.Second, Leer: observados(sock)}}, nil
	}},
	"bambu": {func(c config) bool { return c.Bambu != nil }, func(log *slog.Logger, c config, s map[string]registro.Secreto, _ casa.Almacen, x *salidas) ([]recolector.Modulo, error) {
		cuenta, err := bambu.NuevaCuenta(c.Bambu.Servidor, filepath.Join(c.Almacen, "bambu-cliente"), s)
		if err != nil {
			return nil, err
		}
		m := bambu.NuevoModulo(cuenta, time.Now)
		x.portada = (&bambu.Portadas{Modulo: m, H: web(15 * time.Second), Log: log}).Traer
		return []recolector.Modulo{{Fuente: lectura.Bambu, Cada: time.Minute, EsperaMax: 5 * time.Minute, Correr: m.Correr}}, nil
	}},
	// tapo y dahua son el mismo módulo (go2rtc según el tipo de flujo del inventario): lo arma tapo y dahua lo comparte.
	"tapo": {camaras, func(_ *slog.Logger, c config, _ map[string]registro.Secreto, almacen casa.Almacen, _ *salidas) ([]recolector.Modulo, error) {
		cam, err := casa.NuevasCamaras(c.Go2rtc, almacen, c.FuentesCamaras, web(10*time.Second), red.Tocar)
		if err != nil {
			return nil, err
		}
		return []recolector.Modulo{{Fuente: lectura.Camaras, Cada: time.Minute, Tope: 30 * time.Second, Leer: cam.Leer},
			{Fuente: lectura.Camaras, Cada: time.Minute, Correr: cam.Vigilar}}, nil
	}},
	"dahua": {camaras, nil},
	"onvif": {camaras, nil},
	"rtsp":  {camaras, nil},
	// Los agentes publican en 8883 con TLS; el recolector lee del mismo broker con la cuenta de la PC, con otro ClienteID.
	"agente": {func(c config) bool { return c.Computadora != nil }, func(_ *slog.Logger, c config, s map[string]registro.Secreto, _ casa.Almacen, _ *salidas) ([]recolector.Modulo, error) {
		return []recolector.Modulo{{Fuente: lectura.Agentes, Cada: time.Minute, Correr: casa.Agentes{MQTT: mqtt.Opciones{Dir: c.Computadora.Broker, ClienteID: "tonatiuh-agentes", Usuario: s["MQTT_USUARIO"].Valor(), Contrasena: s["MQTT_CONTRASENA"]}, Ahora: time.Now}.Correr}}, nil
	}},
	"syslog": {func(c config) bool { return c.Syslog != nil }, func(_ *slog.Logger, c config, _ map[string]registro.Secreto, _ casa.Almacen, _ *salidas) ([]recolector.Modulo, error) {
		rec := &syslogred.Receptor{Escucha: c.Syslog.Escucha, Carpeta: c.Syslog.Carpeta, Ahora: time.Now}
		return []recolector.Modulo{{Fuente: lectura.Syslog, Cada: time.Minute, Correr: rec.Correr}}, nil
	}},
}

// leerSwitch: el mismo ritmo para todos los switches; cada uno con su fuente.
func leerSwitch(clave string, leer func(context.Context, lectura.Ordenes) (any, error)) recolector.Modulo {
	return recolector.Modulo{Fuente: lectura.FuenteSwitch(clave), Cada: time.Minute, EnVivo: 10 * time.Second, Tope: 45 * time.Second, Leer: leer}
}

// otroSwitch: su lectura, o, si no se puede armar (le faltan sus secretos), una que dice qué falta: así su fuente se ve caída con su
// motivo y el principal sigue leyéndose.
func otroSwitch(clave, host string, puerto uint16, s map[string]registro.Secreto) func(context.Context, lectura.Ordenes) (any, error) {
	p := "SW_" + strings.ToUpper(strings.ReplaceAll(clave, "-", "_")) + "_"
	sw, err := snmp.Nuevo(snmp.Config{Host: host, Puerto: puerto, Usuario: s[p+"USUARIO"].Valor(), Auth: s[p+"AUTH"], Priv: s[p+"PRIV"]})
	if err == nil {
		m := cisco.NuevoSwitch(sw, time.Now)
		m.Host = host
		return m.Leer
	}
	var falta []string
	for _, n := range []string{"USUARIO", "AUTH", "PRIV"} {
		if s[p+n].Valor() == "" {
			falta = append(falta, p+n)
		}
	}
	if len(falta) > 0 {
		err = errors.New(faltan(falta))
	}
	return func(context.Context, lectura.Ordenes) (any, error) { return nil, err }
}

// modulos arma cada conector por su cuenta: uno sin su bloque queda apagado, y uno a medias o que no se puede armar queda incompleto sin
// tumbar a los demás (antes, cualquiera de esos detenía al recolector entero).
func modulos(log *slog.Logger, c config, s map[string]registro.Secreto, almacen casa.Almacen) (r []recolector.Modulo, ewc *cisco.EWC, portada func(context.Context) ([]byte, error), estados []recolector.EstadoConector) {
	var mapa map[string]any
	j, _ := json.Marshal(c)
	_ = json.Unmarshal(j, &mapa)
	hay := map[string]bool{}
	for k, v := range s {
		hay[k] = v.Valor() != ""
	}
	var x salidas
	porID := map[string]recolector.EstadoConector{}
	for _, id := range orden {
		f, _ := conector.De(id)
		a := armadores[id]
		e := recolector.EstadoConector{ID: id, Estado: "apagado", Falta: []string{}}
		switch {
		case !a.presente(c):
		case len(f.Falta(mapa, hay)) > 0:
			e.Estado, e.Falta = "incompleto", f.Falta(mapa, hay)
			e.Error = faltan(e.Falta)
		case a.armar == nil: // comparte el módulo de otro: tiene su estado
			e.Estado, e.Error = porID[comparten[id]].Estado, porID[comparten[id]].Error
		default:
			x.avisos = nil
			mods, err := a.armar(log, c, s, almacen, &x)
			if err != nil {
				e.Estado, e.Error = "incompleto", err.Error()
				break
			}
			e.Estado, e.Error = "corre", strings.Join(x.avisos, "; ")
			for _, m := range mods {
				m.Conector, m.LecturaKb, m.Minimo = id, f.Tope.LecturaKb, time.Duration(f.Tope.MinimoS)*time.Second
				r = append(r, m)
			}
		}
		if e.Error != "" {
			log.Warn("conector sin correr", "conector", id, "error", e.Error)
		}
		porID[id] = e
		estados = append(estados, e)
	}
	return r, x.ewc, x.portada, estados
}

// faltan «a», «a y b», «a, b y c».
func faltan(l []string) string {
	if len(l) == 1 {
		return "falta " + l[0]
	}
	return "faltan " + strings.Join(l[:len(l)-1], ", ") + " y " + l[len(l)-1]
}

// preguntarLAN: un WS-Discovery en la red de la Pi (lo corre Release con --network host). Con un error de red no escribe nada.
// destinos: nulo = el multicast; en pruebas, direcciones de cámaras de mentira.
func preguntarLAN(carpeta, lan string, puerto int, destinos []string) error {
	var redes []netip.Prefix
	for _, x := range strings.Split(lan, ",") {
		p, err := netip.ParsePrefix(strings.TrimSpace(x))
		if err != nil || !p.Addr().Is4() {
			return fmt.Errorf("-lan: %q no es una red IPv4", x)
		}
		redes = append(redes, p.Masked())
	}
	o := wsd.Opciones{LAN: redes, Puerto: puerto}
	for _, d := range destinos {
		a, err := netip.ParseAddrPort(d)
		if err != nil {
			return err
		}
		o.Destino = append(o.Destino, a)
	}
	ctx, fin := context.WithTimeout(context.Background(), 5*time.Second)
	defer fin()
	r, err := wsd.Preguntar(ctx, o)
	if err != nil {
		return err
	}
	return wsd.Escribir(carpeta, r)
}

func carpetaWSD(c config) string {
	if c.WSD == nil {
		return ""
	}
	return c.WSD.Carpeta
}

// nuevoTplink: el módulo, con su marca en el almacén (bloqueo, contraseña mala y sesión sin cerrar sobreviven al reinicio).
func nuevoTplink(log *slog.Logger, c config, s map[string]registro.Secreto) *tplink.TPLink {
	return &tplink.TPLink{URL: c.Tplink.URL, Puerto: c.Tplink.Puerto, Marca: filepath.Join(c.Almacen, "tplink-bloqueo"), Usuario: s["TPLINK_USUARIO"].Valor(),
		Contrasena: s["TPLINK_CONTRASENA"], H: web(20 * time.Second), Ahora: time.Now, Log: log}
}

// tplinkUnaVez (recolector -tplink-una-vez): una sola vuelta del TP-Link para el ensayo supervisado con el aparato real.
func tplinkUnaVez(ruta string, w io.Writer) error {
	var c config
	if err := arranque.LeerConfig(ruta, &c); err != nil {
		return err
	}
	if c.Tplink == nil || c.Tplink.URL == "" || c.Almacen == "" {
		return errors.New("tplink-una-vez: faltan tplink.url o almacen en la configuración")
	}
	s, err := arranque.Secretos(c.Secretos)
	if err != nil {
		return err
	}
	ctx, fin := context.WithTimeout(context.Background(), time.Minute)
	defer fin()
	return nuevoTplink(slog.Default(), c, s).UnaVez(ctx, w)
}

// observados: lo que el descubridor (en la red del host) dejó en su socket.
func observados(sock string) func(context.Context, lectura.Ordenes) (any, error) {
	h := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", sock)
	}}}
	return func(ctx context.Context, _ lectura.Ordenes) (any, error) {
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
		var x lectura.DatosObservados
		if err := json.NewDecoder(io.LimitReader(w.Body, 4<<20)).Decode(&x); err != nil {
			return nil, err
		}
		return x, nil
	}
}
