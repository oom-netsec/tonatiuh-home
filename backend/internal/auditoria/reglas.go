package auditoria

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	comunidad     = regexp.MustCompile(`^snmp-server community `)
	grupoSNMP     = regexp.MustCompile(`^snmp-server group (\S+) (v1|v2c|v3)(?: (noauth|auth|priv))?`)
	escribe       = regexp.MustCompile(` write (\S+)`)
	vistaSNMP     = regexp.MustCompile(`^snmp-server view (\S+) (\S+) (included|excluded)$`)
	telnet        = regexp.MustCompile(`^transport input (.*\b)?(telnet|all)\b`)
	claveDebil    = regexp.MustCompile(`\bpassword (?:[07] )?\S`)
	sinCierre     = regexp.MustCompile(`^(exec-timeout 0( 0)?|no exec-timeout)$`)
	ssh1          = regexp.MustCompile(`^ip ssh version 1$`)
	dinamico      = regexp.MustCompile(`^switchport mode dynamic`)
	portfastRegla = regexp.MustCompile(`^spanning-tree portfast( edge| trunk| edge trunk)?$`)
	anfitrion     = regexp.MustCompile(`^logging (?:host )?(\d+\.\d+\.\d+\.\d+)(?: transport udp port \d+)?$`)
	trampaFloja   = regexp.MustCompile(`^logging trap (emergencies|alerts|critical|errors|warnings|notifications|[0-5])$`)
	todoElEquipo  = map[string]bool{"interfaces": true, "ifTable": true, "ifEntry": true, "ifMIB": true, "ifXTable": true, "ifXEntry": true, "ciscoMgmt": true, "ciscoVlanMembershipMIB": true, "vmMembershipTable": true, "vmMembershipEntry": true, "powerEthernetMIB": true, "pethPsePortTable": true, "pethPsePortEntry": true, "snmpV2": true, "snmpModules": true, "dot1dBridge": true, "org": true, "dod": true, "system": true, "iso": true, "internet": true, "mib-2": true, "mgmt": true, "private": true, "enterprises": true, "cisco": true, "1": true, "1.3": true, "1.3.6": true, "1.3.6.1": true}
	porPuerto     = map[string]excluye{ // lo que una vista de escritura incluye, y de cada puerto protegido que bloquea esas acciones, qué debe excluir
		"ifAdminStatus":          {[]string{"apagar", "bounce"}, func(p Protegido) string { return "ifAdminStatus." + strconv.Itoa(p.IfIndex) }},
		"ifEntry.7":              {[]string{"apagar", "bounce"}, func(p Protegido) string { return "ifEntry.7." + strconv.Itoa(p.IfIndex) }},
		"vmMembershipEntry.2":    {[]string{"vlan"}, func(p Protegido) string { return "vmMembershipEntry.2." + strconv.Itoa(p.IfIndex) }},
		"vmVlan":                 {[]string{"vlan"}, func(p Protegido) string { return "vmVlan." + strconv.Itoa(p.IfIndex) }},
		"pethPsePortAdminEnable": {[]string{"poe_apagar", "poe_reiniciar"}, func(p Protegido) string { return "pethPsePortAdminEnable.1." + strconv.Itoa(p.N) }},
		"ifAlias":                {}, "ifXEntry.18": {}, "ccdTdrIfAction": {}}
	soloSSH      = regexp.MustCompile(`^transport input (ssh|none)$`)
	entraACL     = regexp.MustCompile(`^access-class (\S+) in\b`)
	metodos      = regexp.MustCompile(`^aaa authentication login (\S+) (.+)$`)
	loginSolo    = regexp.MustCompile(`^(login|no login)$`)
	loginLocal   = regexp.MustCompile(`^login local\b`)
	loginLista   = regexp.MustCompile(`^login authentication (\S+)`)
	modoTroncal  = regexp.MustCompile(`^switchport mode trunk$`)
	sinPortfast  = regexp.MustCompile(`^(?:spanning-tree portfast disable|no spanning-tree portfast)\b`)
	sinBPDU      = regexp.MustCompile(`^(?:spanning-tree bpduguard disable|no spanning-tree bpduguard)\b`)
	reglaGeneral = regexp.MustCompile(`^spanning-tree portfast (?:.* )?default$`)
	copias       = []string{"ccCopyTable", "ccCopyEntry", "ciscoConfigCopyMIB", "ccCopy"}
)

// Lo que cada regla entiende; lo demás es «no se sabe».
var (
	avisoV3          = regexp.MustCompile(`^snmp-server host \S+ (?:vrf \S+ )?(?:traps |informs )?version 3 (?:priv|auth|noauth) \S+`)
	usuarioViejo     = regexp.MustCompile(`^snmp-server user \S+ \S+ (?:remote \S+ )?(?:v1|v2c)\b`)
	grupoViejo       = regexp.MustCompile(`^snmp-server group \S+ (?:v1|v2c)\b`)
	grupoBueno       = regexp.MustCompile(`^snmp-server group \S+ v3 priv(?: |$)`)
	grupoMalo        = regexp.MustCompile(`^snmp-server group \S+ (?:v1|v2c|v3 (?:auth|noauth))(?: |$)`)
	numero           = regexp.MustCompile(`^\d+ `)
	permiteTodo      = regexp.MustCompile(`^permit (?:any\b|0\.0\.0\.0 255\.255\.255\.255|(?:ip|tcp|udp) any\b)`)
	permiteAlgo      = regexp.MustCompile(`^permit (?:host )?\d+\.\d+\.\d+\.\d+(?: 0\.\d+\.\d+\.\d+)?(?: log)?$`)
	publicas         = regexp.MustCompile(`^(?:ip ssh pubkey-chain|crypto pki|crypto key)`)
	claves           = regexp.MustCompile(`(?i)\b(?:password|passwd|key|key-string|psk|passphrase|pre-shared-key|authentication-key|message-digest-key|nopassword)\b`)
	claveBuena       = regexp.MustCompile(`^(?:(?:no )?service password-encryption|no password|security passwords .+|ip ssh .+|aaa .+|login .+|ntp trusted-key .+|snmp-server .+|crypto key .+|key config-key .+)$|\b(?:key|key-string|password|pre-shared-key) 6 \S`)
	claveMala        = regexp.MustCompile(`\b(?:key|key-string|password|passwd|pre-shared-key|md5) [07] \S|^ntp authentication-key |^crypto isakmp key |^(?:radius-server|tacacs-server) .*\bkey \S|^key-string \S|\bmessage-digest-key \d+ md5 \S|\bauthentication-key \S`)
	idLlave          = regexp.MustCompile(`^key \d+$`)
	conSecreto       = regexp.MustCompile(`^(?:enable|username) .*?\bsecret (?:level \d+ )?(\d+) `)
	cierreBueno      = regexp.MustCompile(`^exec-timeout (?:0 [1-9]\d*|[1-9]|[1-5]\d|60)(?: \d+)?$`)
	permitidas       = regexp.MustCompile(`^switchport trunk allowed vlan (.+)$`)
	registroBueno    = regexp.MustCompile(`^logging (?:trap (?:informational|debugging|6|7)|on|buffered(?: .*)?|console.*|monitor.*|facility \S+|history .*|source-interface \S+|origin-id .*|userinfo|snmp-trap .*|synchronous)$|^no logging (?:console|monitor|buffered)$`)
	portfastConocido = regexp.MustCompile(`^spanning-tree portfast(?: edge| trunk| edge trunk| disable| network)?$`)
)

func s1(c *config) (r respuesta) {
	var mal []renglon
	for _, p := range c.todos() {
		t := p.r.t
		switch {
		case !strings.HasPrefix(t, "snmp"):
		case comunidad.MatchString(t), strings.HasPrefix(t, "snmp-server host ") && !avisoV3.MatchString(t), usuarioViejo.MatchString(t), grupoViejo.MatchString(t):
			mal = append(mal, p.r)
		case strings.Contains(t, "community"):
			r.motivo = NoReconocido
		}
	}
	if len(mal) > 0 {
		r.h = append(r.h, c.general("", mal)) // sin comando: llevaría la comunidad
	}
	return r
}

func s2(c *config) (r respuesta) {
	for _, p := range c.todos() {
		f := strings.Fields(p.r.t)
		switch t := p.r.t; {
		case strings.HasPrefix(t, "snmp-server group "):
			if grupoBueno.MatchString(t) {
				continue
			}
			if !grupoMalo.MatchString(t) {
				r.motivo = NoReconocido
				continue
			}
			r.h = append(r.h, c.general(f[2], []renglon{p.r}))
		case strings.HasPrefix(t, "snmp-server user ") && len(f) > 2 && !strings.Contains(t, " priv "):
			r.h = append(r.h, c.general("user "+f[2], []renglon{p.r}))
		case avisoV3.MatchString(t) && !strings.Contains(t, " version 3 priv "):
			r.h = append(r.h, c.general("host "+f[2], []renglon{p.r}))
		}
	}
	return r
}

func s3(c *config) (r respuesta) {
	for _, p := range c.todos() {
		if !strings.HasPrefix(p.r.t, "snmp-server group ") {
			continue
		}
		o, bien := opcionesGrupo(p.r.t)
		if !bien {
			r.motivo = NoReconocido
			continue
		}
		if o["write"] == "" {
			continue
		}
		switch c.lista(o["access"]) {
		case "abierta", "":
			if o["access"] == "" || c.lista(o["access"]) == "abierta" {
				r.h = append(r.h, c.general(strings.Fields(p.r.t)[2], []renglon{p.r}))
			}
		case "?":
			r.motivo = NoReconocido
		}
	}
	return r
}

// opcionesGrupo de SNMP, palabra por palabra. Falso si alguna no se conoce.
func opcionesGrupo(t string) (map[string]string, bool) {
	f, r := strings.Fields(t)[2:], map[string]string{}
	if len(f) < 2 {
		return r, false
	}
	i := 2
	switch f[1] {
	case "v1", "v2c":
	case "v3":
		if len(f) < 3 || f[2] != "priv" && f[2] != "auth" && f[2] != "noauth" {
			return r, false
		}
		i = 3
	default:
		return r, false
	}
	for ; i < len(f); i += 2 {
		if i+1 >= len(f) {
			return r, false
		}
		switch f[i] {
		case "context", "read", "write", "notify", "access":
			r[f[i]] = f[i+1]
		case "match":
		default:
			return r, false
		}
		if f[i] == "access" && f[i+1] == "ipv6" {
			return r, false
		}
	}
	return r, true
}

// lista de acceso: «limita», «abierta», o «?» si no está o no se entiende.
func (c *config) lista(n string) string {
	if n == "" {
		return ""
	}
	hay, duda := false, false
	ver := func(t string) (abierta bool) {
		t = numero.ReplaceAllString(t, "")
		switch {
		case strings.HasPrefix(t, "remark "), strings.HasPrefix(t, "deny "):
		case permiteTodo.MatchString(t):
			return true
		case permiteAlgo.MatchString(t):
		default:
			duda = true
		}
		return false
	}
	for _, b := range c.bloques {
		f := strings.Fields(b.t)
		switch {
		case len(f) > 2 && f[0] == "access-list" && f[1] == n:
			if hay = true; ver(strings.Join(f[2:], " ")) {
				return "abierta"
			}
		case len(f) == 4 && f[0] == "ip" && f[1] == "access-list" && f[3] == n:
			hay = true
			for _, x := range b.dentro {
				if ver(x.t) {
					return "abierta"
				}
			}
		}
	}
	if !hay || duda {
		return "?"
	}
	return "limita"
}

func s4(c *config) (r respuesta) {
	vistas := map[string]renglon{}
	var orden []string
	for _, l := range c.generales(grupoSNMP) {
		if m := escribe.FindStringSubmatch(l.t); m != nil {
			if _, hay := vistas[m[1]]; !hay {
				orden = append(orden, m[1])
			}
			vistas[m[1]] = l
		}
	}
	for _, b := range c.que("snmp-server view ") {
		if !vistaSNMP.MatchString(b.t) {
			r.motivo = NoReconocido
		}
	}
	for _, v := range orden {
		if v == "v1default" { // la de fábrica lo alcanza todo
			r.h = append(r.h, c.general(v, []renglon{vistas[v]}))
			continue
		}
		fuera := map[string]bool{}
		var dentro []renglon
		for _, l := range c.generales(vistaSNMP) {
			m := vistaSNMP.FindStringSubmatch(l.t)
			if m[1] != v {
				continue
			}
			if m[3] == "excluded" {
				fuera[m[2]] = true
			} else {
				dentro = append(dentro, l)
			}
		}
		if len(dentro) == 0 {
			r.motivo = NoReconocido
		}
		var mal []renglon
		var comando []string
		for _, l := range dentro {
			que := vistaSNMP.FindStringSubmatch(l.t)[2]
			ex, conocida := porPuerto[que]
			excluir := ex.de(c.d.Protegidos)
			switch {
			case todoElEquipo[que], slices.Contains(copias, que) && !c.hay("snmp-server tftp-server-list"): // sin esa lista, quien tenga la credencial carga la configuración que quiera
				mal = append(mal, l)
				continue
			case !conocida && !slices.Contains(copias, que):
				r.motivo = NoReconocido
			}
			for _, x := range excluir {
				if !fuera[x] {
					comando = append(comando, "snmp-server view "+v+" "+x+" excluded")
					if len(mal) == 0 || mal[len(mal)-1].n != l.n {
						mal = append(mal, l)
					}
				}
			}
		}
		if len(mal) > 0 {
			r.h = append(r.h, c.general(v, mal, comando...))
		}
	}
	return r
}

func s5(c *config) (r respuesta) {
	vty := c.que("line vty")
	if len(vty) == 0 {
		return respuesta{motivo: NoReconocido}
	}
	for _, b := range vty {
		if l := b.con(telnet); len(l) > 0 {
			r.h = append(r.h, c.en(b, b.t, "", l, "transport input ssh"))
		} else if !b.dice("transport input") {
			r.motivo = Fabrica
		} else if len(b.con(soloSSH)) == 0 {
			r.motivo = NoReconocido
		}
	}
	return r
}

func s6(c *config) (r respuesta) {
	vty := c.que("line vty")
	if len(vty) == 0 {
		return respuesta{motivo: NoReconocido}
	}
	for _, p := range c.todos() { // por IPv6 se entraría por otra lista
		if strings.HasPrefix(p.r.t, "ipv6 ") {
			r.motivo = NoReconocido
		}
	}
	for _, b := range vty {
		if b.dice("transport input none") {
			continue
		}
		l := b.con(entraACL) // la de salida no protege la entrada
		if len(l) == 0 {
			r.h = append(r.h, c.en(b, b.t, "", nil))
			continue
		}
		switch c.lista(entraACL.FindStringSubmatch(l[0].t)[1]) {
		case "abierta":
			r.h = append(r.h, c.en(b, b.t, "", l))
		case "?":
			r.motivo = NoReconocido
		}
	}
	return r
}

func s7(c *config) (r respuesta) {
	for _, b := range c.que("ip http server") {
		r.h = append(r.h, c.general("", []renglon{b.renglon}, "no ip http server"))
		return r
	}
	if !c.hay("no ip http server") {
		r.motivo = Fabrica
	}
	return r
}

func s8(c *config) (r respuesta) {
	for _, p := range c.todos() {
		t := p.r.t
		if publicas.MatchString(p.b.t) || !claves.MatchString(t) || claveBuena.MatchString(t) {
			continue
		}
		f := strings.Fields(t)
		llave := strings.HasPrefix(p.b.t, "key chain ")
		switch {
		case llave && (strings.HasPrefix(t, "key chain ") || idLlave.MatchString(t)):
		case strings.HasPrefix(t, "enable password"):
			r.h = append(r.h, c.general("enable", []renglon{p.r}))
		case f[0] == "username" && len(f) > 1 && (strings.Contains(t+" ", " nopassword ") || claveDebil.MatchString(t)):
			r.h = append(r.h, c.general("username "+f[1], []renglon{p.r}))
		case !p.general && strings.HasPrefix(p.b.t, "line ") && f[0] == "password":
			r.h = append(r.h, c.en(p.b, p.b.t, "", []renglon{p.r}, "no password"))
		case claveMala.MatchString(t), !p.general && (strings.HasPrefix(p.b.t, "radius server ") || strings.HasPrefix(p.b.t, "tacacs server ")) && f[0] == "key" && len(f) > 1 && f[1] != "6":
			if p.general {
				r.h = append(r.h, c.general(f[0], []renglon{p.r}))
			} else {
				r.h = append(r.h, c.en(p.b, p.b.t, "", []renglon{p.r}))
			}
		default:
			r.motivo = NoReconocido
		}
	}
	return r
}

func s9(c *config) (r respuesta) {
	for _, b := range c.bloques {
		m := conSecreto.FindStringSubmatch(b.t)
		if m == nil {
			continue
		}
		objeto := "enable"
		if f := strings.Fields(b.t); f[0] == "username" {
			objeto = "username " + f[1]
		}
		switch m[1] {
		case "8", "9":
		case "4", "5":
			r.h = append(r.h, c.general(objeto, []renglon{b.renglon}))
		default:
			r.motivo = NoReconocido
		}
	}
	return r
}

func s10(c *config) (r respuesta) {
	nuevo := c.hay("aaa new-model")
	listas := map[string][]string{}
	var lista = map[string]renglon{}
	for _, b := range c.bloques {
		if m := metodos.FindStringSubmatch(b.t); m != nil {
			listas[m[1]], lista[m[1]] = strings.Fields(m[2]), b.renglon
		}
	}
	for _, b := range c.que("line ") {
		if strings.HasPrefix(b.t, "line aux") {
			continue
		}
		if !nuevo {
			if l := b.con(loginSolo); len(l) > 0 {
				r.h = append(r.h, c.en(b, b.t, "", l, "login local"))
			} else if len(b.con(loginLocal)) == 0 {
				r.motivo = Fabrica
			}
			continue
		}
		if b.dice("autocommand") || b.dice("login tacacs") {
			r.motivo = NoReconocido
			continue
		}
		nombre, donde := "default", []renglon{}
		if l := b.con(loginLista); len(l) > 0 {
			nombre, donde = loginLista.FindStringSubmatch(l[0].t)[1], l[:1]
		}
		ms, hay := listas[nombre]
		if !hay { // de qué método usa sin lista, no se sabe
			r.motivo = Fabrica
			continue
		}
		switch conUsuario(ms) {
		case "no":
			r.h = append(r.h, c.en(b, b.t, "", append(donde, lista[nombre])))
		case "?":
			r.motivo = NoReconocido
		}
	}
	return r
}

// conUsuario: «si», «no» o «?» según los métodos de entrada, en orden.
func conUsuario(ms []string) string {
	r := "si"
	for i := 0; i < len(ms); i++ {
		switch m := ms[i]; {
		case m == "none", i == 0 && (m == "line" || m == "enable"):
			return "no"
		case m == "local" || m == "local-case":
		case m == "group" && i+1 < len(ms):
			i++ // su nombre
		default: // line o enable después, u otra cosa
			r = "?"
		}
	}
	if len(ms) == 0 {
		return "?"
	}
	return r
}

func s11(c *config) (r respuesta) {
	for _, b := range c.que("line ") {
		if l := b.con(sinCierre); len(l) > 0 {
			r.h = append(r.h, c.en(b, b.t, "", l, "exec-timeout 10 0"))
		} else if b.dice("exec-timeout") && len(b.con(cierreBueno)) == 0 {
			r.motivo = NoReconocido
		}
	}
	return r
}

func s12(c *config) (r respuesta) {
	if l := c.generales(ssh1); len(l) > 0 {
		r.h = append(r.h, c.general("", l, "ip ssh version 2"))
	} else if !c.hay("ip ssh version 2") {
		r.motivo = Fabrica
	}
	return r
}

func s13(c *config) (r respuesta) {
	for _, i := range c.interfaces() {
		dinamica := i.con(dinamico)
		if !i.troncal() && len(dinamica) == 0 {
			continue
		}
		l := i.con(permitidas)
		if len(l) == 0 {
			r.h = append(r.h, c.en(i.bloque, i.puerto, i.puerto, append(i.con(modoTroncal), dinamica...)))
			continue
		}
		n, duda := 0, false
		for _, x := range l {
			k, bien := cuantasVLAN(permitidas.FindStringSubmatch(x.t)[1])
			n, duda = n+k, duda || !bien
		}
		switch {
		case n > muchasVLAN:
			r.h = append(r.h, c.en(i.bloque, i.puerto, i.puerto, l))
		case duda:
			r.motivo = NoReconocido
		}
	}
	return r
}

const muchasVLAN = 1000 // más que esto es «todas»: en la casa hay unas cuantas

// cuantasVLAN dice una lista de IOS.
func cuantasVLAN(t string) (n int, bien bool) {
	t = strings.TrimPrefix(t, "add ")
	switch {
	case t == "none":
		return 0, true
	case t == "all", strings.HasPrefix(t, "except "):
		return 4094, true
	}
	for _, x := range strings.Split(t, ",") {
		a, b, hay := strings.Cut(x, "-")
		if !hay {
			b = a
		}
		i, e1 := strconv.Atoi(a)
		j, e2 := strconv.Atoi(b)
		if e1 != nil || e2 != nil || j < i {
			return 0, false
		}
		n += j - i + 1
	}
	return n, true
}

// s14: la 1 es la de fábrica y no se escribe.
func s14(c *config) (r respuesta) {
	for _, i := range c.interfaces() {
		if i.troncal() && !i.dice("switchport trunk native vlan") {
			r.motivo = Fabrica
		}
	}
	return r
}

func s15(c *config) (r respuesta) {
	for _, i := range c.interfaces() {
		if i.dice("shutdown") || i.dice("no switchport") {
			continue
		}
		if l := i.con(dinamico); len(l) > 0 {
			r.h = append(r.h, c.en(i.bloque, i.puerto, i.puerto, l))
		} else if !i.dice("switchport mode") {
			r.motivo = Fabrica
		} else if !i.troncal() && !i.dice("switchport mode access") {
			r.motivo = NoReconocido
		}
	}
	return r
}

// porGeneral: el portfast o el bpduguard valen para los puertos de acceso por una regla general.
func (c *config) porGeneral(bpdu bool) []renglon {
	return slices.DeleteFunc(c.generales(reglaGeneral), func(x renglon) bool {
		return strings.Contains(x.t, "bpduguard") != bpdu || strings.Contains(x.t, "bpdufilter")
	})
}

func (i interfaz) plantilla(p Puerto) string {
	if p.Intocable || p.EsAP || p.DeRed || i.troncal() || !strings.HasPrefix(i.puerto, "Gi") {
		return ""
	}
	return "pc"
}

func s16(c *config) (r respuesta) {
	if c.d.Puertos == nil {
		return respuesta{motivo: NoSeVe}
	}
	general := len(c.porGeneral(false)) > 0
	for _, i := range c.interfaces() {
		if i.dice("spanning-tree portfast") && len(i.con(portfastConocido)) == 0 {
			r.motivo = NoReconocido
			continue
		}
		p, hay := c.d.Puertos[i.puerto]
		if !hay {
			r.motivo = NoSeVe
			continue
		}
		if !p.Arriba || !p.Final || i.troncal() || len(i.con(portfastRegla)) > 0 {
			continue
		}
		l := i.con(sinPortfast)
		switch {
		case i.dice("source template") && len(l) == 0:
			r.motivo = NoReconocido
		case len(l) > 0 || !general:
			h := c.en(i.bloque, i.puerto, i.puerto, l)
			h.Plantilla = i.plantilla(p)
			r.h = append(r.h, h)
		}
	}
	return r
}

func s17(c *config) (r respuesta) {
	if c.d.Puertos == nil {
		return respuesta{motivo: NoSeVe}
	}
	general := c.porGeneral(false)
	for _, i := range c.interfaces() {
		if i.dice("spanning-tree portfast") && len(i.con(portfastConocido)) == 0 {
			r.motivo = NoReconocido
			continue
		}
		p, hay := c.d.Puertos[i.puerto]
		if !hay {
			r.motivo = NoSeVe
			continue
		}
		if !p.DeRed {
			continue
		}
		l := i.con(portfastRegla)
		if len(l) == 0 && !i.troncal() && len(i.con(sinPortfast)) == 0 { // le vale la regla general
			l = general
		}
		if len(l) > 0 {
			r.h = append(r.h, c.en(i.bloque, i.puerto, i.puerto, l))
		} else if i.dice("source template") {
			r.motivo = NoReconocido
		}
	}
	return r
}

func s18(c *config) (r respuesta) {
	general, portfast := len(c.porGeneral(true)) > 0, c.porGeneral(false)
	for _, i := range c.interfaces() {
		if i.dice("spanning-tree portfast") && len(i.con(portfastConocido)) == 0 {
			r.motivo = NoReconocido
			continue
		}
		l := i.con(sinBPDU)
		tiene := len(i.con(portfastRegla)) > 0 || len(portfast) > 0 && !i.troncal() && len(i.con(sinPortfast)) == 0
		switch {
		case !tiene && i.dice("source template"):
			r.motivo = NoReconocido
		case !tiene || len(l) == 0 && (general || i.dice("spanning-tree bpduguard enable")):
		default:
			h := c.en(i.bloque, i.puerto, i.puerto, l, "spanning-tree bpduguard enable")
			h.Plantilla = i.plantilla(c.d.Puertos[i.puerto])
			r.h = append(r.h, h)
		}
	}
	return r
}

const libreS = 7 * 24 * 3600 // sin enlace más que esto es que nadie lo usa

func s19(c *config) (r respuesta) {
	if c.d.Puertos == nil {
		return respuesta{motivo: NoSeVe}
	}
	for _, i := range c.interfaces() {
		p, hay := c.d.Puertos[i.puerto]
		switch {
		case i.dice("shutdown"):
		case !hay || !p.Arriba && p.CaidoS == 0: // de cuánto lleva sin enlace no se sabe
			r.motivo = NoSeVe
		case !p.Arriba && p.CaidoS > libreS && !p.Intocable:
			r.h = append(r.h, c.en(i.bloque, i.puerto, i.puerto, nil, "shutdown"))
		}
	}
	return r
}

func s20(c *config) (r respuesta) {
	if c.d.Puertos == nil {
		return respuesta{motivo: NoSeVe}
	}
	for _, i := range c.interfaces() {
		p, hay := c.d.Puertos[i.puerto]
		if !hay {
			r.motivo = NoSeVe
		} else if p.Arriba && !i.dice("description") {
			r.h = append(r.h, c.en(i.bloque, i.puerto, i.puerto, nil))
		}
	}
	return r
}

func s21(c *config) (r respuesta) {
	if !c.hay("service timestamps log datetime") {
		r.h = append(r.h, c.general("service timestamps", nil, "service timestamps log datetime msec localtime show-timezone"))
	}
	if !c.hay("ntp server") && !c.hay("sntp server") && !c.hay("ntp peer") {
		r.h = append(r.h, c.general("ntp", nil))
	}
	return r
}

func s22(c *config) (r respuesta) {
	var l []renglon
	llega := false
	for _, p := range c.todos() {
		t := p.r.t
		if !p.general || !strings.HasPrefix(t, "logging ") && !strings.HasPrefix(t, "no logging ") {
			continue
		}
		switch {
		case t == "no logging on":
			r.h = append(r.h, c.general("logging on", []renglon{p.r}, "logging on"))
		case trampaFloja.MatchString(t), t == "no logging trap":
			r.h = append(r.h, c.general("logging trap", []renglon{p.r}, "logging trap informational"))
		case anfitrion.MatchString(t):
			l = append(l, p.r)
			if len(c.d.Pi) == 0 {
				r.motivo = NoReconocido
			}
			llega = llega || slices.Contains(c.d.Pi, anfitrion.FindStringSubmatch(t)[1])
		case registroBueno.MatchString(t):
		default:
			r.motivo = NoReconocido
		}
	}
	if !llega && r.motivo == "" {
		var comando []string
		if len(c.d.Pi) == 1 {
			comando = []string{"logging host " + c.d.Pi[0]}
		}
		r.h = append(r.h, c.general("logging host", l, comando...))
	}
	return r
}

func s23(c *config) (r respuesta) {
	for _, b := range c.que("archive") {
		if b.dice("log config") && b.dice("logging enable") {
			return r
		}
	}
	r.h = append(r.h, c.general("", nil, "archive", "log config", "logging enable", "hidekeys"))
	return r
}

func s24(*config) respuesta { return respuesta{motivo: DosRespaldos} }

// excluye: qué acciones toca una rama de la MIB y cómo se nombra la de un puerto.
type excluye struct {
	acciones []string
	rama     func(Protegido) string
}

// de: las ramas a excluir, de los protegidos que bloquean alguna de sus acciones (en orden de ifIndex). Sin protegidos, ninguna.
func (e excluye) de(l map[string]Protegido) []string {
	var ps []Protegido
	for _, p := range l {
		if p.IfIndex > 0 && e.rama != nil && slices.ContainsFunc(p.Bloquea, func(a string) bool { return slices.Contains(e.acciones, a) }) {
			ps = append(ps, p)
		}
	}
	slices.SortFunc(ps, func(a, b Protegido) int { return a.IfIndex - b.IfIndex })
	var r []string
	for _, p := range ps {
		r = append(r, e.rama(p))
	}
	return r
}
