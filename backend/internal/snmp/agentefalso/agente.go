// Package agentefalso es un equipo SNMPv3 simulado para las pruebas: descubre, autentica, cifra, GET, GETBULK y SET.
package agentefalso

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
	Usuario = "prueba"
	Auth    = "clave-auth-prueba"
	Priv    = "clave-priv-prueba"
	motor   = "\x80\x00\x00\x09\x03\x02\x00\x5e\x00\x00\x01"
)

// Agente guarda OID → int | string | IP.
type Agente struct {
	Puerto uint16
	mu     sync.Mutex
	v      map[string]any
	sets   []Escritura
	// se llama con el candado puesto; puede negar (error) o reaccionar cambiando v. mudo = aplica pero no contesta.
	alEscribir func(v map[string]any, e Escritura) (mudo bool, err error)
	mudo       bool
	con        *net.UDPConn
	g          *gosnmp.GoSNMP
}

// Escritura recibida.
type Escritura struct {
	OID   string
	Valor any
}

// IP es un valor IpAddress.
type IP string

// Nuevo arranca el agente en 127.0.0.1 y lo apaga al terminar la prueba.
func Nuevo(t testing.TB, valores map[string]any) *Agente {
	t.Helper()
	a, cerrar, err := Abrir(valores)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cerrar)
	return a
}

// Abrir arranca el agente fuera de una prueba.
func Abrir(valores map[string]any) (*Agente, func(), error) {
	con, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return nil, nil, err
	}
	a := &Agente{v: valores, con: con, Puerto: uint16(con.LocalAddr().(*net.UDPAddr).Port)}
	a.g = &gosnmp.GoSNMP{Version: gosnmp.Version3, SecurityModel: gosnmp.UserSecurityModel, MsgFlags: gosnmp.AuthPriv, MaxOids: 60,
		Logger: gosnmp.NewLogger(log.New(io.Discard, "", 0)), SecurityParameters: &gosnmp.UsmSecurityParameters{UserName: Usuario, AuthoritativeEngineID: motor,
			AuthenticationProtocol: gosnmp.SHA, AuthenticationPassphrase: Auth, PrivacyProtocol: gosnmp.AES, PrivacyPassphrase: Priv}}
	if err := a.g.SecurityParameters.InitSecurityKeys(); err != nil {
		return nil, nil, err
	}
	fin := make(chan struct{})
	go func() { defer close(fin); a.servir() }()
	return a, func() { _ = con.Close(); <-fin }, nil
}

// Poner cambia un valor.
func (a *Agente) Poner(oid string, v any) { a.mu.Lock(); a.v[oid] = v; a.mu.Unlock() }

// Valor actual.
func (a *Agente) Valor(oid string) any { a.mu.Lock(); defer a.mu.Unlock(); return a.v[oid] }

// Escrituras aceptadas, en orden.
func (a *Agente) Escrituras() []Escritura {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]Escritura{}, a.sets...)
}

func (a *Agente) servir() {
	buf := make([]byte, 65535)
	for {
		n, quien, err := a.con.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if r := a.contestar(append([]byte{}, buf[:n]...)); r != nil {
			_, _ = a.con.WriteToUDP(r, quien)
		}
	}
}

func (a *Agente) paquete(p *gosnmp.SnmpPacket, tipo gosnmp.PDUType, vars []gosnmp.SnmpPDU) *gosnmp.SnmpPacket {
	sp := a.g.SecurityParameters.Copy().(*gosnmp.UsmSecurityParameters)
	sp.Logger = a.g.Logger
	sp.AuthoritativeEngineBoots, sp.AuthoritativeEngineTime = 1, 1
	r := &gosnmp.SnmpPacket{Version: gosnmp.Version3, MsgFlags: gosnmp.AuthPriv, SecurityModel: gosnmp.UserSecurityModel, SecurityParameters: sp,
		ContextEngineID: motor, PDUType: tipo, MsgID: p.MsgID, RequestID: p.RequestID, MsgMaxSize: 65507, Variables: vars, Logger: a.g.Logger}
	_ = sp.InitPacket(r) // sal nueva por respuesta
	return r
}

func (a *Agente) contestar(b []byte) []byte {
	p, err := a.g.UnmarshalTrap(b, false) // verifica firma y descifra
	if err != nil || p == nil || p.MsgFlags&gosnmp.AuthPriv != gosnmp.AuthPriv {
		sin := &gosnmp.GoSNMP{Version: gosnmp.Version3, SecurityModel: gosnmp.UserSecurityModel, Logger: a.g.Logger,
			SecurityParameters: &gosnmp.UsmSecurityParameters{Logger: a.g.Logger}}
		d, err := sin.UnmarshalTrap(b, false)
		if err != nil || d == nil || d.MsgFlags&gosnmp.AuthNoPriv != 0 {
			return nil // firma o usuario malos: silencio
		}
		r := a.paquete(d, gosnmp.Report, []gosnmp.SnmpPDU{{Name: ".1.3.6.1.6.3.15.1.1.4.0", Type: gosnmp.Counter32, Value: uint32(1)}})
		r.MsgFlags = gosnmp.NoAuthNoPriv
		sp := r.SecurityParameters.(*gosnmp.UsmSecurityParameters)
		r.SecurityParameters = &gosnmp.UsmSecurityParameters{AuthoritativeEngineID: motor, AuthoritativeEngineBoots: 1, AuthoritativeEngineTime: 1, Logger: sp.Logger}
		m, _ := r.MarshalMsg()
		return m
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.mudo {
		return nil
	}
	r := a.paquete(p, gosnmp.GetResponse, nil)
	switch p.PDUType {
	case gosnmp.GetRequest:
		for _, x := range p.Variables {
			r.Variables = append(r.Variables, a.pdu(x.Name))
		}
	case gosnmp.GetNextRequest, gosnmp.GetBulkRequest:
		r.Variables = a.siguientes(p.Variables[0].Name, max(1, int(p.MaxRepetitions)))
	case gosnmp.SetRequest:
		for _, x := range p.Variables {
			e := Escritura{x.Name, x.Value}
			if t, es := x.Value.([]byte); es {
				e.Valor = string(t)
			}
			if s, es := x.Value.(string); es && x.Type == gosnmp.IPAddress {
				e.Valor = IP(s)
			}
			if a.alEscribir != nil {
				mudo, err := a.alEscribir(a.v, e)
				if err != nil {
					r.Error = gosnmp.NotWritable
					r.ErrorIndex = 1
					break
				}
				if mudo {
					a.sets = append(a.sets, e)
					a.v[e.OID] = e.Valor
					return nil
				}
			}
			a.sets = append(a.sets, e)
			a.v[e.OID] = e.Valor
		}
		r.Variables = p.Variables
	}
	m, err := r.MarshalMsg()
	if err != nil {
		return nil
	}
	return m
}

func (a *Agente) pdu(oid string) gosnmp.SnmpPDU {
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

func (a *Agente) siguientes(oid string, n int) (r []gosnmp.SnmpPDU) {
	oids := make([]string, 0, len(a.v))
	for k := range a.v {
		oids = append(oids, k)
	}
	sort.Slice(oids, func(i, j int) bool { return menor(oids[i], oids[j]) })
	i := sort.Search(len(oids), func(i int) bool { return menor(oid, oids[i]) })
	for ; i < len(oids) && len(r) < n; i++ {
		r = append(r, a.pdu(oids[i]))
	}
	if len(r) < n {
		r = append(r, gosnmp.SnmpPDU{Name: oid, Type: gosnmp.EndOfMibView})
	}
	return r
}

func menor(a, b string) bool {
	x, y := strings.Split(strings.TrimPrefix(a, "."), "."), strings.Split(strings.TrimPrefix(b, "."), ".")
	for i := range min(len(x), len(y)) {
		if x[i] != y[i] {
			m, _ := strconv.Atoi(x[i])
			n, _ := strconv.Atoi(y[i])
			return m < n
		}
	}
	return len(x) < len(y)
}

// Reaccionar fija qué pasa con cada escritura.
func (a *Agente) Reaccionar(f func(v map[string]any, e Escritura) (mudo bool, err error)) {
	a.mu.Lock()
	a.alEscribir = f
	a.mu.Unlock()
}

// Mudo deja de contestar (o vuelve a hacerlo) lecturas y escrituras.
func (a *Agente) Mudo(si bool) { a.mu.Lock(); a.mudo = si; a.mu.Unlock() }
