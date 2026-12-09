// Package agentefalso es un equipo SNMPv3 simulado para las pruebas: descubre, autentica, cifra, GET, GETBULK y SET.
package fakeagent

import (
	"io"
	"log"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/gosnmp/gosnmp"
)

const (
	User   = "prueba"
	Auth   = "clave-auth-prueba"
	Priv   = "clave-priv-prueba"
	engine = "\x80\x00\x00\x09\x03\x02\x00\x5e\x00\x00\x01"
)

// Agente guarda OID → int | string | IP.
type Agent struct {
	Port uint16
	mu   sync.Mutex
	v    map[string]any
	sets []Write
	// se llama con el candado puesto; puede negar (error) o reaccionar cambiando v. mudo = aplica pero no contesta.
	onWrite func(v map[string]any, e Write) (mute bool, err error)
	mute    bool
	with    *net.UDPConn
	g       *gosnmp.GoSNMP
}

// Escritura recibida.
type Write struct {
	OID   string
	Value any
}

// IP es un valor IpAddress.
type IP string

// Nuevo arranca el agente en 127.0.0.1 y lo apaga al terminar la prueba.
func New(t testing.TB, values map[string]any) *Agent {
	t.Helper()
	a, closeFn, err := Open(values)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeFn)
	return a
}

// Abrir arranca el agente fuera de una prueba.
func Open(values map[string]any) (*Agent, func(), error) {
	with, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return nil, nil, err
	}
	a := &Agent{v: values, with: with, Port: uint16(with.LocalAddr().(*net.UDPAddr).Port)}
	a.g = &gosnmp.GoSNMP{Version: gosnmp.Version3, SecurityModel: gosnmp.UserSecurityModel, MsgFlags: gosnmp.AuthPriv, MaxOids: 60,
		Logger: gosnmp.NewLogger(log.New(io.Discard, "", 0)), SecurityParameters: &gosnmp.UsmSecurityParameters{UserName: User, AuthoritativeEngineID: engine,
			AuthenticationProtocol: gosnmp.SHA, AuthenticationPassphrase: Auth, PrivacyProtocol: gosnmp.AES, PrivacyPassphrase: Priv}}
	if err := a.g.SecurityParameters.InitSecurityKeys(); err != nil {
		return nil, nil, err
	}
	end := make(chan struct{})
	go func() { defer close(end); a.serve() }()
	return a, func() { _ = with.Close(); <-end }, nil
}

// Poner cambia un valor.
func (a *Agent) Set(oid string, v any) { a.mu.Lock(); a.v[oid] = v; a.mu.Unlock() }

// Valor actual.
func (a *Agent) Value(oid string) any { a.mu.Lock(); defer a.mu.Unlock(); return a.v[oid] }

// Escrituras aceptadas, en orden.
func (a *Agent) Writes() []Write {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]Write{}, a.sets...)
}

func (a *Agent) serve() {
	buf := make([]byte, 65535)
	for {
		n, who, err := a.with.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if r := a.answer(append([]byte{}, buf[:n]...)); r != nil {
			_, _ = a.with.WriteToUDP(r, who)
		}
	}
}

func (a *Agent) pkg(p *gosnmp.SnmpPacket, typ gosnmp.PDUType, vars []gosnmp.SnmpPDU) *gosnmp.SnmpPacket {
	sp := a.g.SecurityParameters.Copy().(*gosnmp.UsmSecurityParameters)
	sp.Logger = a.g.Logger
	sp.AuthoritativeEngineBoots, sp.AuthoritativeEngineTime = 1, 1
	r := &gosnmp.SnmpPacket{Version: gosnmp.Version3, MsgFlags: gosnmp.AuthPriv, SecurityModel: gosnmp.UserSecurityModel, SecurityParameters: sp,
		ContextEngineID: engine, PDUType: typ, MsgID: p.MsgID, RequestID: p.RequestID, MsgMaxSize: 65507, Variables: vars, Logger: a.g.Logger}
	_ = sp.InitPacket(r) // sal nueva por respuesta
	return r
}

func (a *Agent) answer(b []byte) []byte {
	p, err := a.g.UnmarshalTrap(b, false) // verifica firma y descifra
	if err != nil || p == nil || p.MsgFlags&gosnmp.AuthPriv != gosnmp.AuthPriv {
		no := &gosnmp.GoSNMP{Version: gosnmp.Version3, SecurityModel: gosnmp.UserSecurityModel, Logger: a.g.Logger,
			SecurityParameters: &gosnmp.UsmSecurityParameters{Logger: a.g.Logger}}
		d, err := no.UnmarshalTrap(b, false)
		if err != nil || d == nil || d.MsgFlags&gosnmp.AuthNoPriv != 0 {
			return nil // firma o usuario malos: silencio
		}
		r := a.pkg(d, gosnmp.Report, []gosnmp.SnmpPDU{{Name: ".1.3.6.1.6.3.15.1.1.4.0", Type: gosnmp.Counter32, Value: uint32(1)}})
		r.MsgFlags = gosnmp.NoAuthNoPriv
		sp := r.SecurityParameters.(*gosnmp.UsmSecurityParameters)
		r.SecurityParameters = &gosnmp.UsmSecurityParameters{AuthoritativeEngineID: engine, AuthoritativeEngineBoots: 1, AuthoritativeEngineTime: 1, Logger: sp.Logger}
		m, _ := r.MarshalMsg()
		return m
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.mute {
		return nil
	}
	r := a.pkg(p, gosnmp.GetResponse, nil)
	switch p.PDUType {
	case gosnmp.GetRequest:
		for _, x := range p.Variables {
			r.Variables = append(r.Variables, a.pdu(x.Name))
		}
	case gosnmp.GetNextRequest, gosnmp.GetBulkRequest:
		r.Variables = a.next(p.Variables[0].Name, max(1, int(p.MaxRepetitions)))
	case gosnmp.SetRequest:
		for _, x := range p.Variables {
			e := Write{x.Name, x.Value}
			if t, is := x.Value.([]byte); is {
				e.Value = string(t)
			}
			if s, is := x.Value.(string); is && x.Type == gosnmp.IPAddress {
				e.Value = IP(s)
			}
			if a.onWrite != nil {
				mute, err := a.onWrite(a.v, e)
				if err != nil {
					r.Error = gosnmp.NotWritable
					r.ErrorIndex = 1
					break
				}
				if mute {
					a.sets = append(a.sets, e)
					a.v[e.OID] = e.Value
					return nil
				}
			}
			a.sets = append(a.sets, e)
			a.v[e.OID] = e.Value
		}
		r.Variables = p.Variables
	}
	m, err := r.MarshalMsg()
	if err != nil {
		return nil
	}
	return m
}

func (a *Agent) pdu(oid string) gosnmp.SnmpPDU {
	switch v := a.v[oid].(type) {
	case int:
		return gosnmp.SnmpPDU{Name: oid, Type: gosnmp.Integer, Value: v}
	case int64:
		return gosnmp.SnmpPDU{Name: oid, Type: gosnmp.Counter64, Value: uint64(v)}
	case string:
		return gosnmp.SnmpPDU{Name: oid, Type: gosnmp.OctetString, Value: v}
	case IP:
		return gosnmp.SnmpPDU{Name: oid, Type: gosnmp.IPAddress, Value: string(v)}
	}
	return gosnmp.SnmpPDU{Name: oid, Type: gosnmp.NoSuchInstance}
}

func (a *Agent) next(oid string, n int) (r []gosnmp.SnmpPDU) {
	oids := make([]string, 0, len(a.v))
	for k := range a.v {
		oids = append(oids, k)
	}
	sort.Slice(oids, func(i, j int) bool { return smaller(oids[i], oids[j]) })
	i := sort.Search(len(oids), func(i int) bool { return smaller(oid, oids[i]) })
	for ; i < len(oids) && len(r) < n; i++ {
		r = append(r, a.pdu(oids[i]))
	}
	if len(r) < n {
		r = append(r, gosnmp.SnmpPDU{Name: oid, Type: gosnmp.EndOfMibView})
	}
	return r
}

func smaller(a, b string) bool {
	x, and := strings.Split(strings.TrimPrefix(a, "."), "."), strings.Split(strings.TrimPrefix(b, "."), ".")
	for i := range min(len(x), len(and)) {
		if x[i] != and[i] {
			m, _ := strconv.Atoi(x[i])
			n, _ := strconv.Atoi(and[i])
			return m < n
		}
	}
	return len(x) < len(and)
}

// Reaccionar fija qué pasa con cada escritura.
func (a *Agent) React(f func(v map[string]any, e Write) (mute bool, err error)) {
	a.mu.Lock()
	a.onWrite = f
	a.mu.Unlock()
}

// Mudo deja de contestar (o vuelve a hacerlo) lecturas y escrituras.
func (a *Agent) Mute(yes bool) { a.mu.Lock(); a.mute = yes; a.mu.Unlock() }
