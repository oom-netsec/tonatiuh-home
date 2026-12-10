// Package fakeagent is a simulated SNMPv3 device for tests: discovery, authentication, encryption, GET, GETBULK and SET.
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
	User   = "test"
	Auth   = "clave-auth-prueba"
	Priv   = "clave-priv-prueba"
	engine = "\x80\x00\x00\x09\x03\x02\x00\x5e\x00\x00\x01"
)

// Agent keeps OID → int | string | IP.
type Agent struct {
	Port      uint16
	community string // SetCommunity
	mu        sync.Mutex
	v         map[string]any
	sets      []Write
	// called with the lock held; it may refuse (error) or react by changing v. mute = applies but does not answer.
	onWrite func(v map[string]any, e Write) (mute bool, err error)
	mute    bool
	con     *net.UDPConn
	g       *gosnmp.GoSNMP
}

// Write received.
type Write struct {
	OID   string
	Value any
}

// IP is an IpAddress value.
type IP string

// New starts the agent on 127.0.0.1 and stops it when the test ends.
func New(t testing.TB, values map[string]any) *Agent {
	t.Helper()
	a, closeFn, err := Open(values)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeFn)
	return a
}

// Options of an agent other than New's (SHA-1 and AES).
type Options struct {
	SHA256 bool // authentication
	DES    bool // privacy
}

// NewWith is New with other protocols.
func NewWith(t testing.TB, values map[string]any, o Options) *Agent {
	t.Helper()
	auth, priv := gosnmp.SHA, gosnmp.AES
	if o.SHA256 {
		auth = gosnmp.SHA256
	}
	if o.DES {
		priv = gosnmp.DES
	}
	a, closeFn, err := open(values, auth, priv)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeFn)
	return a
}

// NewSHA256 is New with SHA-256 authentication (SHA-1 in New).
func NewSHA256(t testing.TB, values map[string]any) *Agent {
	t.Helper()
	a, closeFn, err := open(values, gosnmp.SHA256, gosnmp.AES)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeFn)
	return a
}

// Open starts the agent outside a test.
func Open(values map[string]any) (*Agent, func(), error) { return open(values, gosnmp.SHA, gosnmp.AES) }

func open(values map[string]any, auth gosnmp.SnmpV3AuthProtocol, priv gosnmp.SnmpV3PrivProtocol) (*Agent, func(), error) {
	con, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return nil, nil, err
	}
	a := &Agent{v: values, con: con, Port: uint16(con.LocalAddr().(*net.UDPAddr).Port)}
	a.g = &gosnmp.GoSNMP{Version: gosnmp.Version3, SecurityModel: gosnmp.UserSecurityModel, MsgFlags: gosnmp.AuthPriv, MaxOids: 60,
		Logger: gosnmp.NewLogger(log.New(io.Discard, "", 0)), SecurityParameters: &gosnmp.UsmSecurityParameters{UserName: User, AuthoritativeEngineID: engine,
			AuthenticationProtocol: auth, AuthenticationPassphrase: Auth, PrivacyProtocol: priv, PrivacyPassphrase: Priv}}
	if err := a.g.SecurityParameters.InitSecurityKeys(); err != nil {
		return nil, nil, err
	}
	end := make(chan struct{})
	go func() { defer close(end); a.serve() }()
	return a, func() { _ = con.Close(); <-end }, nil
}

// Set changes a value.
func (a *Agent) Set(oid string, v any) { a.mu.Lock(); a.v[oid] = v; a.mu.Unlock() }

// Value is the current value.
func (a *Agent) Value(oid string) any { a.mu.Lock(); defer a.mu.Unlock(); return a.v[oid] }

// Writes accepted, in order.
func (a *Agent) Writes() []Write {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]Write{}, a.sets...)
}

func (a *Agent) serve() {
	buf := make([]byte, 65535)
	for {
		n, who, err := a.con.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if r := a.answer(append([]byte{}, buf[:n]...)); r != nil {
			_, _ = a.con.WriteToUDP(r, who)
		}
	}
}

func (a *Agent) pkg(p *gosnmp.SnmpPacket, typ gosnmp.PDUType, vars []gosnmp.SnmpPDU) *gosnmp.SnmpPacket {
	sp := a.g.SecurityParameters.Copy().(*gosnmp.UsmSecurityParameters)
	sp.Logger = a.g.Logger
	sp.AuthoritativeEngineBoots, sp.AuthoritativeEngineTime = 1, 1
	r := &gosnmp.SnmpPacket{Version: gosnmp.Version3, MsgFlags: gosnmp.AuthPriv, SecurityModel: gosnmp.UserSecurityModel, SecurityParameters: sp,
		ContextEngineID: engine, PDUType: typ, MsgID: p.MsgID, RequestID: p.RequestID, MsgMaxSize: 65507, Variables: vars, Logger: a.g.Logger}
	_ = sp.InitPacket(r) // fresh salt per answer
	return r
}

// v2c is version 1 on the wire (SEQUENCE, then INTEGER 1).
func v2c(b []byte) bool {
	i := 2
	if len(b) > 1 && b[1]&0x80 != 0 {
		i += int(b[1] & 0x7f)
	}
	return len(b) > i+2 && b[0] == 0x30 && b[i] == 0x02 && b[i+1] == 0x01 && b[i+2] == 0x01
}

func (a *Agent) answer(b []byte) []byte {
	if v2c(b) {
		a.mu.Lock()
		c := a.community
		a.mu.Unlock()
		p, err := (&gosnmp.GoSNMP{Version: gosnmp.Version2c, Community: c, Logger: a.g.Logger}).SnmpDecodePacket(b)
		if c == "" || err != nil || p.Community != c {
			return nil // wrong community: silence, as a real agent
		}
		return a.respond(p, &gosnmp.SnmpPacket{Version: gosnmp.Version2c, Community: c, PDUType: gosnmp.GetResponse, RequestID: p.RequestID, Logger: a.g.Logger})
	}
	p, err := a.g.UnmarshalTrap(b, false) // checks the signature and decrypts
	if err != nil || p == nil || p.MsgFlags&gosnmp.AuthPriv != gosnmp.AuthPriv {
		sin := &gosnmp.GoSNMP{Version: gosnmp.Version3, SecurityModel: gosnmp.UserSecurityModel, Logger: a.g.Logger,
			SecurityParameters: &gosnmp.UsmSecurityParameters{Logger: a.g.Logger}}
		d, err := sin.UnmarshalTrap(b, false)
		if err != nil || d == nil || d.MsgFlags&gosnmp.AuthNoPriv != 0 {
			return nil // bad signature or user: silence
		}
		r := a.pkg(d, gosnmp.Report, []gosnmp.SnmpPDU{{Name: ".1.3.6.1.6.3.15.1.1.4.0", Type: gosnmp.Counter32, Value: uint32(1)}})
		r.MsgFlags = gosnmp.NoAuthNoPriv
		sp := r.SecurityParameters.(*gosnmp.UsmSecurityParameters)
		r.SecurityParameters = &gosnmp.UsmSecurityParameters{AuthoritativeEngineID: engine, AuthoritativeEngineBoots: 1, AuthoritativeEngineTime: 1, Logger: sp.Logger}
		m, _ := r.MarshalMsg()
		return m
	}
	return a.respond(p, a.pkg(p, gosnmp.GetResponse, nil))
}

func (a *Agent) respond(p, r *gosnmp.SnmpPacket) []byte {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.mute {
		return nil
	}
	switch p.PDUType {
	case gosnmp.GetRequest:
		for _, x := range p.Variables {
			r.Variables = append(r.Variables, a.pdu(x.Name))
		}
	case gosnmp.GetNextRequest, gosnmp.GetBulkRequest:
		r.Variables = a.next(p.Variables[0].Name, max(1, int(p.MaxRepetitions)))
	case gosnmp.SetRequest:
		if p.Version == gosnmp.Version2c {
			r.Error, r.ErrorIndex, r.Variables = gosnmp.NoAccess, 1, p.Variables
			break
		}
		for _, x := range p.Variables {
			e := Write{x.Name, x.Value}
			if t, es := x.Value.([]byte); es {
				e.Value = string(t)
			}
			if s, es := x.Value.(string); es && x.Type == gosnmp.IPAddress {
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

// React sets what happens to each write.
func (a *Agent) React(f func(v map[string]any, e Write) (mute bool, err error)) {
	a.mu.Lock()
	a.onWrite = f
	a.mu.Unlock()
}

// Mute stops answering (or answers again) reads and writes.
func (a *Agent) Mute(si bool) { a.mu.Lock(); a.mute = si; a.mu.Unlock() }

// SetCommunity makes it also answer SNMP v2c with that community (read only: a SET gets noAccess).
func (a *Agent) SetCommunity(c string) { a.mu.Lock(); a.community = c; a.mu.Unlock() }
