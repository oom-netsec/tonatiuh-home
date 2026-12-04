// Package importador lee UNA vez el inventario.yaml y el casa.yaml de casa-panel y los convierte al inventario nuevo.
package importador

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"

	yaml "go.yaml.in/yaml/v4"

	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/lectura"
)

const altoPisoCm = 260 // el mismo que usa hoy el cálculo de distancias

type viejo struct {
	Red     string `yaml:"red"`
	Bloques []struct {
		Titulo       string    `yaml:"titulo"`
		Color        string    `yaml:"color"`
		Caja         []float64 `yaml:"caja"`
		Subsecciones []struct {
			Titulo   string    `yaml:"titulo"`
			Caja     []float64 `yaml:"caja"`
			Columnas int       `yaml:"columnas"`
			Equipos  []equipo  `yaml:"equipos"`
		} `yaml:"subsecciones"`
	} `yaml:"bloques"`
	Enlaces       []yaml.Node `yaml:"enlaces"`
	WiFiConocidos []conocido  `yaml:"wifi_conocidos"`
	Presencia     []conocido  `yaml:"presencia"`
	Protegidos    map[string]struct {
		Bloquear    []string `yaml:"bloquear"`
		Aviso       string   `yaml:"aviso"`
		VPNBloquear []string `yaml:"vpn_bloquear"`
	} `yaml:"protegidos"`
	Direcciones struct {
		DHCPDesde  int        `yaml:"dhcp_desde"`
		TablaHasta int        `yaml:"tabla_hasta"`
		Otros      []conocido `yaml:"otros"`
	} `yaml:"direcciones"`
}

type equipo struct {
	Slug       string    `yaml:"slug"`
	Nombre     string    `yaml:"nombre"`
	IP         string    `yaml:"ip"`
	Detalle    string    `yaml:"detalle"`
	Icono      string    `yaml:"icono"`
	Asignacion string    `yaml:"asignacion"`
	MAC        string    `yaml:"mac"`
	Monitor    string    `yaml:"monitor"`
	Calidad    bool      `yaml:"calidad"`
	Syslog     bool      `yaml:"syslog"`
	Celda      []float64 `yaml:"celda"`
	Estado     *struct {
		Tipo     string `yaml:"tipo"`
		Apagable bool   `yaml:"apagable"`
	} `yaml:"estado"`
	Video *struct {
		Tipo    string `yaml:"tipo"`
		Canales int    `yaml:"canales"`
	} `yaml:"video"`
	Plano *struct {
		Piso     string    `yaml:"piso"`
		X        float64   `yaml:"x"`
		Y        float64   `yaml:"y"`
		Angulo   *float64  `yaml:"angulo"`
		Etiqueta []float64 `yaml:"etiqueta"`
		WiFi     string    `yaml:"wifi"`
	} `yaml:"plano"`
}

type conocido struct {
	MAC        string `yaml:"mac"`
	Nombre     string `yaml:"nombre"`
	Tipo       string `yaml:"tipo"`
	IP         string `yaml:"ip"`
	Asignacion string `yaml:"asignacion"`
}

type casa struct {
	Terreno []float64 `yaml:"terreno"`
	Pisos   []struct {
		ID      string `yaml:"id"`
		Titulo  string `yaml:"titulo"`
		Cuartos []struct {
			Nombre   string      `yaml:"nombre"`
			Poligono [][]float64 `yaml:"poligono"`
			Color    string      `yaml:"color"`
			Nota     string      `yaml:"nota"`
			Estilo   string      `yaml:"estilo"`
			Etiqueta []float64   `yaml:"etiqueta"`
			Acostado []float64   `yaml:"etiqueta_acostado"`
			Vertical bool        `yaml:"vertical"`
		} `yaml:"cuartos"`
		Escalera *struct {
			Nombre   string      `yaml:"nombre"`
			Poligono [][]float64 `yaml:"poligono"`
		} `yaml:"escalera"`
		Entrada [][]float64 `yaml:"entrada"`
	} `yaml:"pisos"`
}

// Protegido es una regla de puerto para el archivo del ejecutor.
type Protegido struct {
	Bloquea    []string `json:"bloquea,omitempty"`
	Aviso      string   `json:"aviso,omitempty"`
	VPNBloquea []string `json:"vpnBloquea,omitempty"`
}

// Resultado de convertir. Avisos dice lo que no se trajo y por qué.
type Resultado struct {
	inventario.Importacion
	Protegidos map[string]Protegido
	Avisos     []string
}

var tipoDeIcono = map[string]string{"web": "internet", "router-network": "modem", "switch": "switch", "server-network": "controlador", "access-point": "ap",
	"router-wireless": "router", "cctv": "camara", "raspberry-pi": "servidor", "desktop-tower-monitor": "computadora", "laptop": "laptop", "speaker": "bocina",
	"television": "tv", "washing-machine": "lavadora", "power-socket-us": "enchufe", "printer": "impresora", "printer-3d": "impresora3d", "cellphone": "telefono"}

var tipoDePresencia = map[string]string{"iphone": "telefono", "ipad": "tableta"}

var reglaDeEstado = map[string]string{"camaras": "camaras", "switch": "switch", "zylant_box": "computadora", "impresora_hp": "impresora", "fijo": "fijo"}

// Convertir lee los dos archivos.
func Convertir(inv, plano io.Reader) (*Resultado, error) {
	var v viejo
	var c casa
	if err := leer(inv, &v); err != nil {
		return nil, fmt.Errorf("inventario: %w", err)
	}
	if err := leer(plano, &c); err != nil {
		return nil, fmt.Errorf("casa: %w", err)
	}
	r := &Resultado{Protegidos: map[string]Protegido{}}
	r.Red = inventario.Red{Prefijo: v.Red + ".0/24", DHCPDesde: fmt.Sprintf("%s.%d", v.Red, v.Direcciones.DHCPDesde), Hasta: v.Direcciones.TablaHasta}
	r.Diagrama = inventario.Diagrama{ID: inventario.Principal, Titulo: "Red de la casa", Nodos: []inventario.Nodo{}, Grupos: []inventario.Grupo{}}
	r.casa(c)
	if err := r.bloques(v); err != nil {
		return nil, err
	}
	if err := r.otros(v); err != nil {
		return nil, err
	}
	for p, x := range v.Protegidos {
		r.Protegidos[p] = Protegido{cambiar(x.Bloquear), x.Aviso, cambiar(x.VPNBloquear)}
	}
	for _, p := range []string{"Gi0/1", "Gi0/3"} { // por ahí sale internet y llega la Pi: su VLAN no se cambia (tampoco la deja el switch)
		if x, hay := r.Protegidos[p]; hay && !slices.Contains(x.Bloquea, "vlan") {
			x.Bloquea = append(x.Bloquea, "vlan")
			r.Protegidos[p] = x
		}
	}
	return r, nil
}

func cambiar(acciones []string) []string { // «cable» de la app vieja es «probar_cable» en el contrato
	for i, a := range acciones {
		if a == "cable" {
			acciones[i] = "probar_cable"
		}
	}
	return acciones
}

func leer(f io.Reader, destino any) error {
	t, err := io.ReadAll(io.LimitReader(f, 4<<20))
	if err != nil {
		return err
	}
	return yaml.NewDecoder(bytes.NewReader(t)).Decode(destino)
}

func (r *Resultado) casa(c casa) {
	for _, p := range c.Pisos {
		n := inventario.Piso{ID: p.ID, Titulo: p.Titulo, AlturaCm: altoPisoCm, Muros: [][]float64{}, Cuartos: []inventario.Cuarto{}}
		if len(c.Terreno) == 2 {
			w, h := c.Terreno[0], c.Terreno[1]
			n.Muros = append(n.Muros, []float64{0, 0, w, 0, w, h, 0, h, 0, 0})
		}
		for _, q := range p.Cuartos {
			if len(q.Poligono) < 3 {
				r.Avisos = append(r.Avisos, "cuarto sin contorno: "+q.Nombre)
				continue
			}
			muro := []float64{}
			x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
			for _, pt := range append(slices.Clone(q.Poligono), q.Poligono[0]) {
				if len(pt) != 2 {
					continue
				}
				muro = append(muro, pt[0], pt[1])
				x0, y0, x1, y1 = min(x0, pt[0]), min(y0, pt[1]), max(x1, pt[0]), max(y1, pt[1])
			}
			n.Muros = append(n.Muros, muro)
			n.Cuartos = append(n.Cuartos, inventario.Cuarto{Nombre: q.Nombre, X: x0, Y: y0, Ancho: x1 - x0, Fondo: y1 - y0, Puntos: q.Poligono, Color: q.Color, Nota: q.Nota, Estilo: q.Estilo, Etiqueta: q.Etiqueta, Vertical: q.Vertical, Acostado: q.Acostado})
		}
		n.Dibujo.Entrada = p.Entrada
		if p.Escalera != nil {
			n.Dibujo.Escalera, n.Dibujo.EscaleraNombre = p.Escalera.Poligono, p.Escalera.Nombre
		}
		r.Pisos = append(r.Pisos, n)
	}
}

func (r *Resultado) bloques(v viejo) error {
	porSlug := map[string]string{}
	for _, b := range v.Bloques {
		if len(b.Caja) != 4 {
			return fmt.Errorf("el bloque %q no tiene caja", b.Titulo)
		}
		g := inventario.Grupo{ID: ids.Nuevo(), Titulo: b.Titulo, Color: b.Color, X: b.Caja[0], Y: b.Caja[1], Ancho: b.Caja[2], Alto: b.Caja[3]}
		r.Diagrama.Grupos = append(r.Diagrama.Grupos, g)
		for _, s := range b.Subsecciones {
			if len(s.Caja) != 4 || s.Columnas < 1 {
				return fmt.Errorf("la subsección %q no tiene caja o columnas", s.Titulo)
			}
			celdas, filas := make([][]float64, len(s.Equipos)), 1.0
			for i, e := range s.Equipos {
				celdas[i] = e.Celda
				if len(e.Celda) != 2 {
					celdas[i] = []float64{float64(i % s.Columnas), float64(i / s.Columnas)}
				}
				filas = max(filas, celdas[i][1]+1)
			}
			ancho, alto := s.Caja[2]/float64(s.Columnas), (s.Caja[3]-40)/filas
			for i, e := range s.Equipos {
				n, err := convertir(v.Red, e)
				if err != nil {
					return err
				}
				if n == nil {
					r.Avisos = append(r.Avisos, e.Nombre+": es un rango, no un equipo; no se importa")
					continue
				}
				porSlug[e.Slug] = n.ID
				r.Equipos = append(r.Equipos, n)
				r.Diagrama.Nodos = append(r.Diagrama.Nodos, inventario.Nodo{Equipo: n.ID, Grupo: &g.ID,
					X: s.Caja[0] + ancho*(celdas[i][0]+.5) - 100, Y: s.Caja[1] + 40 + alto*(celdas[i][1]+.5) - 30}) // la esquina de la tarjeta de 200 × 60 del editor
			}
		}
	}
	for _, x := range v.Enlaces {
		a, b, estilo, err := enlace(x)
		if err != nil {
			return err
		}
		if porSlug[a] == "" || porSlug[b] == "" {
			return fmt.Errorf("enlace con equipo inexistente: %s → %s", a, b)
		}
		tipo := estilo
		if strings.HasPrefix(estilo, "wifi") {
			tipo = "wifi"
		}
		r.Enlaces = append(r.Enlaces, inventario.Enlace{ID: ids.Nuevo(), A: inventario.Extremo{Equipo: porSlug[a]}, B: inventario.Extremo{Equipo: porSlug[b]}, Tipo: tipo, Origen: "manual"})
	}
	return nil
}

func enlace(n yaml.Node) (a, b, estilo string, err error) {
	if n.Kind == yaml.SequenceNode {
		var l []string
		if err = n.Decode(&l); err == nil && len(l) < 3 {
			err = fmt.Errorf("enlace incompleto en la línea %d", n.Line)
		}
		if err != nil {
			return
		}
		return l[0], l[1], l[2], nil
	}
	var m struct {
		Desde  string `yaml:"desde"`
		Hasta  string `yaml:"hasta"`
		Estilo string `yaml:"estilo"`
	}
	err = n.Decode(&m)
	return m.Desde, m.Hasta, m.Estilo, err
}

func convertir(red string, e equipo) (*inventario.Equipo, error) {
	if strings.HasSuffix(e.IP, "+") {
		return nil, nil
	}
	tipo := tipoDeIcono[strings.TrimPrefix(e.Icono, "mdi:")]
	if tipo == "" {
		tipo = "otro"
	}
	n := &inventario.Equipo{ID: ids.Nuevo(), Nombre: e.Nombre, Tipo: tipo, Icono: tipo, Modelo: e.Detalle, Etapa: inventario.EnUso, Interfaces: []inventario.Interfaz{}, Flujos: []inventario.Flujo{},
		Vigilancia: inventario.Vigilancia{Tipo: "ninguna", Calidad: e.Calidad}}
	i, err := interfaz(red, e.IP, e.MAC, e.Asignacion)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", e.Nombre, err)
	}
	if i != nil {
		n.Interfaces = append(n.Interfaces, *i)
	}
	switch {
	case e.Monitor == "ping":
		n.Vigilancia.Tipo = "ping"
	case strings.HasPrefix(e.Monitor, "tcp:"):
		p, err := strconv.Atoi(e.Monitor[4:])
		if err != nil {
			return nil, fmt.Errorf("%s: monitor %q", e.Nombre, e.Monitor)
		}
		n.Vigilancia.Tipo, n.Vigilancia.Puerto = "tcp", &p
	}
	regla := ""
	if e.Estado != nil {
		n.Vigilancia.SeApagaAProposito = e.Estado.Apagable
		regla = reglaDeEstado[e.Estado.Tipo]
	}
	if tipo == "internet" {
		regla = "internet"
	}
	if regla != "" {
		n.RolRed.Regla = &regla
		if regla == "camaras" || regla == "computadora" || regla == "internet" {
			n.Vigilancia.Tipo = "fuente" // lo dice su propia fuente, no un ping
		}
	}
	n.RolRed.EmisorSyslog = e.Syslog
	if p := e.Plano; p != nil {
		n.Lugar = &inventario.Lugar{Piso: p.Piso, X: p.X, Y: p.Y, Angulo: p.Angulo, Etiqueta: p.Etiqueta}
		n.RolRed.PuntoFijo = e.MAC != ""
		if p.WiFi != "" {
			ap := strings.ToUpper(p.WiFi[:1]) + p.WiFi[1:]
			n.RolRed.AP = &ap
		}
	}
	if e.Video != nil {
		switch e.Video.Tipo {
		case "dahua":
			n.Tipo, n.Icono = "dvr", "dvr"
			for c := range e.Video.Canales {
				k := c + 1
				n.Flujos = append(n.Flujos, inventario.Flujo{Tipo: "dahua", Canal: &k, Secreto: "falta"})
			}
		case "tapo":
			n.Flujos = append(n.Flujos, inventario.Flujo{Tipo: "tapo", Secreto: "falta"})
		default:
			return nil, fmt.Errorf("%s: video %q", e.Nombre, e.Video.Tipo)
		}
	}
	return n, nil
}

func interfaz(red, ip, mac, asignacion string) (*inventario.Interfaz, error) {
	if ip == "" && mac == "" {
		return nil, nil
	}
	i := &inventario.Interfaz{ID: ids.Nuevo(), ModoIP: "ninguna"}
	if mac != "" {
		m := lectura.MAC(mac)
		if m == "" {
			return nil, fmt.Errorf("MAC inválida")
		}
		i.MAC = &m
	}
	if ip != "" {
		x := red + ip
		i.IPEsperada = &x
		i.ModoIP = strings.ToLower(asignacion)
		if i.ModoIP == "" {
			i.ModoIP = "dhcp"
		}
	}
	if i.ModoIP == "dhcp" { // una IP de DHCP puede cambiar: la identidad es la MAC y no se «espera» ninguna IP
		i.IPEsperada = nil
	}
	if !slices.Contains([]string{"fija", "reserva", "dhcp", "ninguna"}, i.ModoIP) {
		return nil, fmt.Errorf("asignación desconocida: %s", asignacion)
	}
	return i, nil
}

func (r *Resultado) porMAC(mac string) *inventario.Equipo {
	for _, e := range r.Equipos {
		if slices.Contains(e.MACs(), mac) {
			return e
		}
	}
	return nil
}

func (r *Resultado) otros(v viejo) error {
	agregar := func(c conocido) (*inventario.Equipo, error) {
		i, err := interfaz(v.Red, c.IP, c.MAC, c.Asignacion)
		if err != nil || i == nil || i.MAC == nil {
			return nil, fmt.Errorf("%s: hace falta su MAC (%w)", c.Nombre, err)
		}
		if i.ModoIP == "ninguna" {
			i.ModoIP = "dhcp"
		}
		if e := r.porMAC(*i.MAC); e != nil {
			return e, nil
		}
		e := &inventario.Equipo{ID: ids.Nuevo(), Nombre: c.Nombre, Tipo: "otro", Icono: "otro", Etapa: inventario.EnUso, Interfaces: []inventario.Interfaz{*i}, Flujos: []inventario.Flujo{},
			Vigilancia: inventario.Vigilancia{Tipo: "ninguna"}}
		if strings.HasPrefix(c.Nombre, "sin identificar") {
			e.Etapa = inventario.Aprobado
		}
		r.Equipos = append(r.Equipos, e)
		return e, nil
	}
	for _, c := range slices.Concat(v.Direcciones.Otros, v.WiFiConocidos) {
		if _, err := agregar(c); err != nil {
			return err
		}
	}
	for _, c := range v.Presencia {
		e, err := agregar(c)
		if err != nil {
			return err
		}
		e.RolRed.Presencia = true
		if e.Tipo == "otro" {
			e.Tipo = tipoDePresencia[c.Tipo]
			if e.Tipo == "" {
				e.Tipo = "otro"
			}
			e.Icono = e.Tipo
		}
		e.Nombre, e.Etapa = c.Nombre, inventario.EnUso
	}
	return nil
}

// Acostados lee de un casa.yaml dónde va cada rótulo en la versión acostada: piso → cuarto → lugar. Lo demás no se mira.
func Acostados(f io.Reader) ([]inventario.Rotulo, error) {
	var c casa
	if err := yaml.NewDecoder(f).Decode(&c); err != nil {
		return nil, fmt.Errorf("casa: %w", err)
	}
	var l []inventario.Rotulo
	for _, p := range c.Pisos {
		for _, q := range p.Cuartos {
			if q.Acostado != nil {
				l = append(l, inventario.Rotulo{Piso: p.ID, Cuarto: q.Nombre, Lugar: q.Acostado})
			}
		}
	}
	return l, nil
}
