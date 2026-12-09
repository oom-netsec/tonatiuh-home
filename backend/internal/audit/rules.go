package audit

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	community    = regexp.MustCompile(`^snmp-server community `)
	snmpGroup    = regexp.MustCompile(`^snmp-server group (\S+) (v1|v2c|v3)(?: (noauth|auth|priv))?`)
	writes       = regexp.MustCompile(` write (\S+)`)
	snmpSeen     = regexp.MustCompile(`^snmp-server view (\S+) (\S+) (included|excluded)$`)
	telnet       = regexp.MustCompile(`^transport input (.*\b)?(telnet|all)\b`)
	weakKey      = regexp.MustCompile(`\bpassword (?:[07] )?\S`)
	noClose      = regexp.MustCompile(`^(exec-timeout 0( 0)?|no exec-timeout)$`)
	ssh1         = regexp.MustCompile(`^ip ssh version 1$`)
	dynamic      = regexp.MustCompile(`^switchport mode dynamic`)
	rulePortfast = regexp.MustCompile(`^spanning-tree portfast( edge| trunk| edge trunk)?$`)
	host         = regexp.MustCompile(`^logging (?:host )?(\d+\.\d+\.\d+\.\d+)(?: transport udp port \d+)?$`)
	looseTrap    = regexp.MustCompile(`^logging trap (emergencies|alerts|critical|errors|warnings|notifications|[0-5])$`)
	wholeDevice  = map[string]bool{"interfaces": true, "ifTable": true, "ifEntry": true, "ifMIB": true, "ifXTable": true, "ifXEntry": true, "ciscoMgmt": true, "ciscoVlanMembershipMIB": true, "vmMembershipTable": true, "vmMembershipEntry": true, "powerEthernetMIB": true, "pethPsePortTable": true, "pethPsePortEntry": true, "snmpV2": true, "snmpModules": true, "dot1dBridge": true, "org": true, "dod": true, "system": true, "iso": true, "internet": true, "mib-2": true, "mgmt": true, "private": true, "enterprises": true, "cisco": true, "1": true, "1.3": true, "1.3.6": true, "1.3.6.1": true}
	byPort       = map[string]excludes{ // lo que una vista de escritura incluye, y de cada puerto protegido que bloquea esas acciones, qué debe excluir
		"ifAdminStatus":          {[]string{"apagar", "bounce"}, func(p Protected) string { return "ifAdminStatus." + strconv.Itoa(p.IfIndex) }},
		"ifEntry.7":              {[]string{"apagar", "bounce"}, func(p Protected) string { return "ifEntry.7." + strconv.Itoa(p.IfIndex) }},
		"vmMembershipEntry.2":    {[]string{"vlan"}, func(p Protected) string { return "vmMembershipEntry.2." + strconv.Itoa(p.IfIndex) }},
		"vmVlan":                 {[]string{"vlan"}, func(p Protected) string { return "vmVlan." + strconv.Itoa(p.IfIndex) }},
		"pethPsePortAdminEnable": {[]string{"poe_apagar", "poe_reiniciar"}, func(p Protected) string { return "pethPsePortAdminEnable.1." + strconv.Itoa(p.N) }},
		"ifAlias":                {}, "ifXEntry.18": {}, "ccdTdrIfAction": {}}
	sshOnly     = regexp.MustCompile(`^transport input (ssh|none)$`)
	aclEnters   = regexp.MustCompile(`^access-class (\S+) in\b`)
	methods     = regexp.MustCompile(`^aaa authentication login (\S+) (.+)$`)
	onlyLogin   = regexp.MustCompile(`^(login|no login)$`)
	loginLocal  = regexp.MustCompile(`^login local\b`)
	listLogin   = regexp.MustCompile(`^login authentication (\S+)`)
	trunkMode   = regexp.MustCompile(`^switchport mode trunk$`)
	noPortfast  = regexp.MustCompile(`^(?:spanning-tree portfast disable|no spanning-tree portfast)\b`)
	noBPDU      = regexp.MustCompile(`^(?:spanning-tree bpduguard disable|no spanning-tree bpduguard)\b`)
	generalRule = regexp.MustCompile(`^spanning-tree portfast (?:.* )?default$`)
	archives    = []string{"ccCopyTable", "ccCopyEntry", "ciscoConfigCopyMIB", "ccCopy"}
)

// Lo que cada regla entiende; lo demás es «no se sabe».
var (
	v3Warning       = regexp.MustCompile(`^snmp-server host \S+ (?:vrf \S+ )?(?:traps |informs )?version 3 (?:priv|auth|noauth) \S+`)
	oldUser         = regexp.MustCompile(`^snmp-server user \S+ \S+ (?:remote \S+ )?(?:v1|v2c)\b`)
	oldGroup        = regexp.MustCompile(`^snmp-server group \S+ (?:v1|v2c)\b`)
	goodGroup       = regexp.MustCompile(`^snmp-server group \S+ v3 priv(?: |$)`)
	badGroup        = regexp.MustCompile(`^snmp-server group \S+ (?:v1|v2c|v3 (?:auth|noauth))(?: |$)`)
	number          = regexp.MustCompile(`^\d+ `)
	allAllows       = regexp.MustCompile(`^permit (?:any\b|0\.0\.0\.0 255\.255\.255\.255|(?:ip|tcp|udp) any\b)`)
	somethingAllows = regexp.MustCompile(`^permit (?:host )?\d+\.\d+\.\d+\.\d+(?: 0\.\d+\.\d+\.\d+)?(?: log)?$`)
	public          = regexp.MustCompile(`^(?:ip ssh pubkey-chain|crypto pki|crypto key)`)
	keys            = regexp.MustCompile(`(?i)\b(?:password|passwd|key|key-string|psk|passphrase|pre-shared-key|authentication-key|message-digest-key|nopassword)\b`)
	goodKey         = regexp.MustCompile(`^(?:(?:no )?service password-encryption|no password|security passwords .+|ip ssh .+|aaa .+|login .+|ntp trusted-key .+|snmp-server .+|crypto key .+|key config-key .+)$|\b(?:key|key-string|password|pre-shared-key) 6 \S`)
	badKey          = regexp.MustCompile(`\b(?:key|key-string|password|passwd|pre-shared-key|md5) [07] \S|^ntp authentication-key |^crypto isakmp key |^(?:radius-server|tacacs-server) .*\bkey \S|^key-string \S|\bmessage-digest-key \d+ md5 \S|\bauthentication-key \S`)
	keyId           = regexp.MustCompile(`^key \d+$`)
	withSecret      = regexp.MustCompile(`^(?:enable|username) .*?\bsecret (?:level \d+ )?(\d+) `)
	goodClose       = regexp.MustCompile(`^exec-timeout (?:0 [1-9]\d*|[1-9]|[1-5]\d|60)(?: \d+)?$`)
	allowed         = regexp.MustCompile(`^switchport trunk allowed vlan (.+)$`)
	goodLogging     = regexp.MustCompile(`^logging (?:trap (?:informational|debugging|6|7)|on|buffered(?: .*)?|console.*|monitor.*|facility \S+|history .*|source-interface \S+|origin-id .*|userinfo|snmp-trap .*|synchronous)$|^no logging (?:console|monitor|buffered)$`)
	knownPortfast   = regexp.MustCompile(`^spanning-tree portfast(?: edge| trunk| edge trunk| disable| network)?$`)
)

func s1(c *config) (r response) {
	var bad []line
	for _, p := range c.all() {
		t := p.r.t
		switch {
		case !strings.HasPrefix(t, "snmp"):
		case community.MatchString(t), strings.HasPrefix(t, "snmp-server host ") && !v3Warning.MatchString(t), oldUser.MatchString(t), oldGroup.MatchString(t):
			bad = append(bad, p.r)
		case strings.Contains(t, "community"):
			r.reason = NotRecognized
		}
	}
	if len(bad) > 0 {
		r.h = append(r.h, c.general("", bad)) // sin comando: llevaría la comunidad
	}
	return r
}

func s2(c *config) (r response) {
	for _, p := range c.all() {
		f := strings.Fields(p.r.t)
		switch t := p.r.t; {
		case strings.HasPrefix(t, "snmp-server group "):
			if goodGroup.MatchString(t) {
				continue
			}
			if !badGroup.MatchString(t) {
				r.reason = NotRecognized
				continue
			}
			r.h = append(r.h, c.general(f[2], []line{p.r}))
		case strings.HasPrefix(t, "snmp-server user ") && len(f) > 2 && !strings.Contains(t, " priv "):
			r.h = append(r.h, c.general("user "+f[2], []line{p.r}))
		case v3Warning.MatchString(t) && !strings.Contains(t, " version 3 priv "):
			r.h = append(r.h, c.general("host "+f[2], []line{p.r}))
		}
	}
	return r
}

func s3(c *config) (r response) {
	for _, p := range c.all() {
		if !strings.HasPrefix(p.r.t, "snmp-server group ") {
			continue
		}
		or, good := groupOptions(p.r.t)
		if !good {
			r.reason = NotRecognized
			continue
		}
		if or["write"] == "" {
			continue
		}
		switch c.list(or["access"]) {
		case "abierta", "":
			if or["access"] == "" || c.list(or["access"]) == "abierta" {
				r.h = append(r.h, c.general(strings.Fields(p.r.t)[2], []line{p.r}))
			}
		case "?":
			r.reason = NotRecognized
		}
	}
	return r
}

// opcionesGrupo de SNMP, palabra por palabra. Falso si alguna no se conoce.
func groupOptions(t string) (map[string]string, bool) {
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
func (c *config) list(n string) string {
	if n == "" {
		return ""
	}
	there, doubt := false, false
	view := func(t string) (open bool) {
		t = number.ReplaceAllString(t, "")
		switch {
		case strings.HasPrefix(t, "remark "), strings.HasPrefix(t, "deny "):
		case allAllows.MatchString(t):
			return true
		case somethingAllows.MatchString(t):
		default:
			doubt = true
		}
		return false
	}
	for _, b := range c.blocks {
		f := strings.Fields(b.t)
		switch {
		case len(f) > 2 && f[0] == "access-list" && f[1] == n:
			if there = true; view(strings.Join(f[2:], " ")) {
				return "abierta"
			}
		case len(f) == 4 && f[0] == "ip" && f[1] == "access-list" && f[3] == n:
			there = true
			for _, x := range b.inside {
				if view(x.t) {
					return "abierta"
				}
			}
		}
	}
	if !there || doubt {
		return "?"
	}
	return "limita"
}

func s4(c *config) (r response) {
	views := map[string]line{}
	var order []string
	for _, l := range c.globals(snmpGroup) {
		if m := writes.FindStringSubmatch(l.t); m != nil {
			if _, there := views[m[1]]; !there {
				order = append(order, m[1])
			}
			views[m[1]] = l
		}
	}
	for _, b := range c.what("snmp-server view ") {
		if !snmpSeen.MatchString(b.t) {
			r.reason = NotRecognized
		}
	}
	for _, v := range order {
		if v == "v1default" { // la de fábrica lo alcanza todo
			r.h = append(r.h, c.general(v, []line{views[v]}))
			continue
		}
		outside := map[string]bool{}
		var inside []line
		for _, l := range c.globals(snmpSeen) {
			m := snmpSeen.FindStringSubmatch(l.t)
			if m[1] != v {
				continue
			}
			if m[3] == "excluded" {
				outside[m[2]] = true
			} else {
				inside = append(inside, l)
			}
		}
		if len(inside) == 0 {
			r.reason = NotRecognized
		}
		var bad []line
		var command []string
		for _, l := range inside {
			what := snmpSeen.FindStringSubmatch(l.t)[2]
			ex, known := byPort[what]
			exclude := ex.de(c.d.Protected)
			switch {
			case wholeDevice[what], slices.Contains(archives, what) && !c.there("snmp-server tftp-server-list"): // sin esa lista, quien tenga la credencial carga la configuración que quiera
				bad = append(bad, l)
				continue
			case !known && !slices.Contains(archives, what):
				r.reason = NotRecognized
			}
			for _, x := range exclude {
				if !outside[x] {
					command = append(command, "snmp-server view "+v+" "+x+" excluded")
					if len(bad) == 0 || bad[len(bad)-1].n != l.n {
						bad = append(bad, l)
					}
				}
			}
		}
		if len(bad) > 0 {
			r.h = append(r.h, c.general(v, bad, command...))
		}
	}
	return r
}

func s5(c *config) (r response) {
	vty := c.what("line vty")
	if len(vty) == 0 {
		return response{reason: NotRecognized}
	}
	for _, b := range vty {
		if l := b.with(telnet); len(l) > 0 {
			r.h = append(r.h, c.in(b, b.t, "", l, "transport input ssh"))
		} else if !b.says("transport input") {
			r.reason = Factory
		} else if len(b.with(sshOnly)) == 0 {
			r.reason = NotRecognized
		}
	}
	return r
}

func s6(c *config) (r response) {
	vty := c.what("line vty")
	if len(vty) == 0 {
		return response{reason: NotRecognized}
	}
	for _, p := range c.all() { // por IPv6 se entraría por otra lista
		if strings.HasPrefix(p.r.t, "ipv6 ") {
			r.reason = NotRecognized
		}
	}
	for _, b := range vty {
		if b.says("transport input none") {
			continue
		}
		l := b.with(aclEnters) // la de salida no protege la entrada
		if len(l) == 0 {
			r.h = append(r.h, c.in(b, b.t, "", nil))
			continue
		}
		switch c.list(aclEnters.FindStringSubmatch(l[0].t)[1]) {
		case "abierta":
			r.h = append(r.h, c.in(b, b.t, "", l))
		case "?":
			r.reason = NotRecognized
		}
	}
	return r
}

func s7(c *config) (r response) {
	for _, b := range c.what("ip http server") {
		r.h = append(r.h, c.general("", []line{b.line}, "no ip http server"))
		return r
	}
	if !c.there("no ip http server") {
		r.reason = Factory
	}
	return r
}

func s8(c *config) (r response) {
	for _, p := range c.all() {
		t := p.r.t
		if public.MatchString(p.b.t) || !keys.MatchString(t) || goodKey.MatchString(t) {
			continue
		}
		f := strings.Fields(t)
		key := strings.HasPrefix(p.b.t, "key chain ")
		switch {
		case key && (strings.HasPrefix(t, "key chain ") || keyId.MatchString(t)):
		case strings.HasPrefix(t, "enable password"):
			r.h = append(r.h, c.general("enable", []line{p.r}))
		case f[0] == "username" && len(f) > 1 && (strings.Contains(t+" ", " nopassword ") || weakKey.MatchString(t)):
			r.h = append(r.h, c.general("username "+f[1], []line{p.r}))
		case !p.general && strings.HasPrefix(p.b.t, "line ") && f[0] == "password":
			r.h = append(r.h, c.in(p.b, p.b.t, "", []line{p.r}, "no password"))
		case badKey.MatchString(t), !p.general && (strings.HasPrefix(p.b.t, "radius server ") || strings.HasPrefix(p.b.t, "tacacs server ")) && f[0] == "key" && len(f) > 1 && f[1] != "6":
			if p.general {
				r.h = append(r.h, c.general(f[0], []line{p.r}))
			} else {
				r.h = append(r.h, c.in(p.b, p.b.t, "", []line{p.r}))
			}
		default:
			r.reason = NotRecognized
		}
	}
	return r
}

func s9(c *config) (r response) {
	for _, b := range c.blocks {
		m := withSecret.FindStringSubmatch(b.t)
		if m == nil {
			continue
		}
		object := "enable"
		if f := strings.Fields(b.t); f[0] == "username" {
			object = "username " + f[1]
		}
		switch m[1] {
		case "8", "9":
		case "4", "5":
			r.h = append(r.h, c.general(object, []line{b.line}))
		default:
			r.reason = NotRecognized
		}
	}
	return r
}

func s10(c *config) (r response) {
	newer := c.there("aaa new-model")
	lists := map[string][]string{}
	var list = map[string]line{}
	for _, b := range c.blocks {
		if m := methods.FindStringSubmatch(b.t); m != nil {
			lists[m[1]], list[m[1]] = strings.Fields(m[2]), b.line
		}
	}
	for _, b := range c.what("line ") {
		if strings.HasPrefix(b.t, "line aux") {
			continue
		}
		if !newer {
			if l := b.with(onlyLogin); len(l) > 0 {
				r.h = append(r.h, c.in(b, b.t, "", l, "login local"))
			} else if len(b.with(loginLocal)) == 0 {
				r.reason = Factory
			}
			continue
		}
		if b.says("autocommand") || b.says("login tacacs") {
			r.reason = NotRecognized
			continue
		}
		name, where := "default", []line{}
		if l := b.with(listLogin); len(l) > 0 {
			name, where = listLogin.FindStringSubmatch(l[0].t)[1], l[:1]
		}
		ms, there := lists[name]
		if !there { // de qué método usa sin lista, no se sabe
			r.reason = Factory
			continue
		}
		switch withUser(ms) {
		case "no":
			r.h = append(r.h, c.in(b, b.t, "", append(where, list[name])))
		case "?":
			r.reason = NotRecognized
		}
	}
	return r
}

// conUsuario: «si», «no» o «?» según los métodos de entrada, en orden.
func withUser(ms []string) string {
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

func s11(c *config) (r response) {
	for _, b := range c.what("line ") {
		if l := b.with(noClose); len(l) > 0 {
			r.h = append(r.h, c.in(b, b.t, "", l, "exec-timeout 10 0"))
		} else if b.says("exec-timeout") && len(b.with(goodClose)) == 0 {
			r.reason = NotRecognized
		}
	}
	return r
}

func s12(c *config) (r response) {
	if l := c.globals(ssh1); len(l) > 0 {
		r.h = append(r.h, c.general("", l, "ip ssh version 2"))
	} else if !c.there("ip ssh version 2") {
		r.reason = Factory
	}
	return r
}

func s13(c *config) (r response) {
	for _, i := range c.interfaces() {
		dyn := i.with(dynamic)
		if !i.trunk() && len(dyn) == 0 {
			continue
		}
		l := i.with(allowed)
		if len(l) == 0 {
			r.h = append(r.h, c.in(i.blk, i.port, i.port, append(i.with(trunkMode), dyn...)))
			continue
		}
		n, doubt := 0, false
		for _, x := range l {
			k, good := countVLAN(allowed.FindStringSubmatch(x.t)[1])
			n, doubt = n+k, doubt || !good
		}
		switch {
		case n > manyVLAN:
			r.h = append(r.h, c.in(i.blk, i.port, i.port, l))
		case doubt:
			r.reason = NotRecognized
		}
	}
	return r
}

const manyVLAN = 1000 // más que esto es «todas»: en la casa hay unas cuantas

// cuantasVLAN dice una lista de IOS.
func countVLAN(t string) (n int, good bool) {
	t = strings.TrimPrefix(t, "add ")
	switch {
	case t == "none":
		return 0, true
	case t == "all", strings.HasPrefix(t, "except "):
		return 4094, true
	}
	for _, x := range strings.Split(t, ",") {
		a, b, there := strings.Cut(x, "-")
		if !there {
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
func s14(c *config) (r response) {
	for _, i := range c.interfaces() {
		if i.trunk() && !i.says("switchport trunk native vlan") {
			r.reason = Factory
		}
	}
	return r
}

func s15(c *config) (r response) {
	for _, i := range c.interfaces() {
		if i.says("shutdown") || i.says("no switchport") {
			continue
		}
		if l := i.with(dynamic); len(l) > 0 {
			r.h = append(r.h, c.in(i.blk, i.port, i.port, l))
		} else if !i.says("switchport mode") {
			r.reason = Factory
		} else if !i.trunk() && !i.says("switchport mode access") {
			r.reason = NotRecognized
		}
	}
	return r
}

// porGeneral: el portfast o el bpduguard valen para los puertos de acceso por una regla general.
func (c *config) byGeneral(bpdu bool) []line {
	return slices.DeleteFunc(c.globals(generalRule), func(x line) bool {
		return strings.Contains(x.t, "bpduguard") != bpdu || strings.Contains(x.t, "bpdufilter")
	})
}

func (i iface) template(p Port) string {
	if p.Untouchable || p.IsAP || p.FromNetwork || i.trunk() || !strings.HasPrefix(i.port, "Gi") {
		return ""
	}
	return "pc"
}

func s16(c *config) (r response) {
	if c.d.Ports == nil {
		return response{reason: UnknownSees}
	}
	general := len(c.byGeneral(false)) > 0
	for _, i := range c.interfaces() {
		if i.says("spanning-tree portfast") && len(i.with(knownPortfast)) == 0 {
			r.reason = NotRecognized
			continue
		}
		p, there := c.d.Ports[i.port]
		if !there {
			r.reason = UnknownSees
			continue
		}
		if !p.Up || !p.Final || i.trunk() || len(i.with(rulePortfast)) > 0 {
			continue
		}
		l := i.with(noPortfast)
		switch {
		case i.says("source template") && len(l) == 0:
			r.reason = NotRecognized
		case len(l) > 0 || !general:
			h := c.in(i.blk, i.port, i.port, l)
			h.Template = i.template(p)
			r.h = append(r.h, h)
		}
	}
	return r
}

func s17(c *config) (r response) {
	if c.d.Ports == nil {
		return response{reason: UnknownSees}
	}
	general := c.byGeneral(false)
	for _, i := range c.interfaces() {
		if i.says("spanning-tree portfast") && len(i.with(knownPortfast)) == 0 {
			r.reason = NotRecognized
			continue
		}
		p, there := c.d.Ports[i.port]
		if !there {
			r.reason = UnknownSees
			continue
		}
		if !p.FromNetwork {
			continue
		}
		l := i.with(rulePortfast)
		if len(l) == 0 && !i.trunk() && len(i.with(noPortfast)) == 0 { // le vale la regla general
			l = general
		}
		if len(l) > 0 {
			r.h = append(r.h, c.in(i.blk, i.port, i.port, l))
		} else if i.says("source template") {
			r.reason = NotRecognized
		}
	}
	return r
}

func s18(c *config) (r response) {
	general, portfast := len(c.byGeneral(true)) > 0, c.byGeneral(false)
	for _, i := range c.interfaces() {
		if i.says("spanning-tree portfast") && len(i.with(knownPortfast)) == 0 {
			r.reason = NotRecognized
			continue
		}
		l := i.with(noBPDU)
		has := len(i.with(rulePortfast)) > 0 || len(portfast) > 0 && !i.trunk() && len(i.with(noPortfast)) == 0
		switch {
		case !has && i.says("source template"):
			r.reason = NotRecognized
		case !has || len(l) == 0 && (general || i.says("spanning-tree bpduguard enable")):
		default:
			h := c.in(i.blk, i.port, i.port, l, "spanning-tree bpduguard enable")
			h.Template = i.template(c.d.Ports[i.port])
			r.h = append(r.h, h)
		}
	}
	return r
}

const freeS = 7 * 24 * 3600 // sin enlace más que esto es que nadie lo usa

func s19(c *config) (r response) {
	if c.d.Ports == nil {
		return response{reason: UnknownSees}
	}
	for _, i := range c.interfaces() {
		p, there := c.d.Ports[i.port]
		switch {
		case i.says("shutdown"):
		case !there || !p.Up && p.DownS == 0: // de cuánto lleva sin enlace no se sabe
			r.reason = UnknownSees
		case !p.Up && p.DownS > freeS && !p.Untouchable:
			r.h = append(r.h, c.in(i.blk, i.port, i.port, nil, "shutdown"))
		}
	}
	return r
}

func s20(c *config) (r response) {
	if c.d.Ports == nil {
		return response{reason: UnknownSees}
	}
	for _, i := range c.interfaces() {
		p, there := c.d.Ports[i.port]
		if !there {
			r.reason = UnknownSees
		} else if p.Up && !i.says("description") {
			r.h = append(r.h, c.in(i.blk, i.port, i.port, nil))
		}
	}
	return r
}

func s21(c *config) (r response) {
	if !c.there("service timestamps log datetime") {
		r.h = append(r.h, c.general("service timestamps", nil, "service timestamps log datetime msec localtime show-timezone"))
	}
	if !c.there("ntp server") && !c.there("sntp server") && !c.there("ntp peer") {
		r.h = append(r.h, c.general("ntp", nil))
	}
	return r
}

func s22(c *config) (r response) {
	var l []line
	arrives := false
	for _, p := range c.all() {
		t := p.r.t
		if !p.general || !strings.HasPrefix(t, "logging ") && !strings.HasPrefix(t, "no logging ") {
			continue
		}
		switch {
		case t == "no logging on":
			r.h = append(r.h, c.general("logging on", []line{p.r}, "logging on"))
		case looseTrap.MatchString(t), t == "no logging trap":
			r.h = append(r.h, c.general("logging trap", []line{p.r}, "logging trap informational"))
		case host.MatchString(t):
			l = append(l, p.r)
			if len(c.d.Pi) == 0 {
				r.reason = NotRecognized
			}
			arrives = arrives || slices.Contains(c.d.Pi, host.FindStringSubmatch(t)[1])
		case goodLogging.MatchString(t):
		default:
			r.reason = NotRecognized
		}
	}
	if !arrives && r.reason == "" {
		var command []string
		if len(c.d.Pi) == 1 {
			command = []string{"logging host " + c.d.Pi[0]}
		}
		r.h = append(r.h, c.general("logging host", l, command...))
	}
	return r
}

func s23(c *config) (r response) {
	for _, b := range c.what("archive") {
		if b.says("log config") && b.says("logging enable") {
			return r
		}
	}
	r.h = append(r.h, c.general("", nil, "archive", "log config", "logging enable", "hidekeys"))
	return r
}

func s24(*config) response { return response{reason: TwoBackups} }

// excluye: qué acciones toca una rama de la MIB y cómo se nombra la de un puerto.
type excludes struct {
	actions []string
	branch  func(Protected) string
}

// de: las ramas a excluir, de los protegidos que bloquean alguna de sus acciones (en orden de ifIndex). Sin protegidos, ninguna.
func (e excludes) de(l map[string]Protected) []string {
	var ps []Protected
	for _, p := range l {
		if p.IfIndex > 0 && e.branch != nil && slices.ContainsFunc(p.Blocks, func(a string) bool { return slices.Contains(e.actions, a) }) {
			ps = append(ps, p)
		}
	}
	slices.SortFunc(ps, func(a, b Protected) int { return a.IfIndex - b.IfIndex })
	var r []string
	for _, p := range ps {
		r = append(r, e.branch(p))
	}
	return r
}
