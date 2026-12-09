// Package snmp es el cliente SNMPv3 (SHA/AES, authPriv) del recolector y del ejecutor, con valores simples: enteros y textos.
package snmp

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gosnmp/gosnmp"

	"tonatiuh/backend/internal/logging"
)

// Config de acceso a un equipo.
type Config struct {
	Host, User string
	Auth, Priv logging.Secret
	Port       uint16        // 0 = 161
	Wait       time.Duration // por intento; 0 = 5 s
	MaxRows    int           // tope por tabla; 0 = 5000
}

// Cliente de un equipo. Una petición a la vez.
type Client struct {
	c  Config
	mu sync.Mutex
	g  *gosnmp.GoSNMP
}

// Nuevo no toca la red: conecta al primer uso.
func New(c Config) (*Client, error) {
	if c.Host == "" || c.User == "" || len(c.Auth.Value()) < 8 || len(c.Priv.Value()) < 8 {
		return nil, errors.New("SNMP: faltan host, usuario o contraseñas (8 caracteres o más)")
	}
	if c.Port == 0 {
		c.Port = 161
	}
	if c.Wait == 0 {
		c.Wait = 5 * time.Second
	}
	if c.MaxRows == 0 {
		c.MaxRows = 5000
	}
	return &Client{c: c}, nil
}

func (c *Client) connection(ctx context.Context) (*gosnmp.GoSNMP, error) {
	if c.g == nil {
		g := &gosnmp.GoSNMP{Target: c.c.Host, Port: c.c.Port, Version: gosnmp.Version3, Timeout: c.c.Wait, Retries: 1, MaxRepetitions: 25, MaxOids: 60,
			SecurityModel: gosnmp.UserSecurityModel, MsgFlags: gosnmp.AuthPriv, SecurityParameters: &gosnmp.UsmSecurityParameters{UserName: c.c.User,
				AuthenticationProtocol: gosnmp.SHA, AuthenticationPassphrase: c.c.Auth.Value(), PrivacyProtocol: gosnmp.AES, PrivacyPassphrase: c.c.Priv.Value()}}
		if err := g.ConnectIPv4(); err != nil {
			return nil, clean(err)
		}
		c.g = g
	}
	c.g.Context = ctx
	return c.g, nil
}

// con da la conexión a f y la tira si algo falla: el siguiente intento negocia de nuevo (el equipo pudo reiniciarse).
func (c *Client) with(ctx context.Context, f func(*gosnmp.GoSNMP) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	g, err := c.connection(ctx)
	if err == nil {
		err = f(g)
	}
	if err != nil {
		c.closeFn()
		return clean(err)
	}
	return nil
}

func (c *Client) closeFn() {
	if c.g != nil && c.g.Conn != nil {
		_ = c.g.Conn.Close()
	}
	c.g = nil
}

// Cerrar suelta la conexión.
func (c *Client) Close() { c.mu.Lock(); c.closeFn(); c.mu.Unlock() }

func clean(err error) error {
	t := err.Error()
	if len(t) > 160 {
		t = t[:160]
	}
	return fmt.Errorf("SNMP: %s", t)
}

// ErrRechazado: el equipo contestó que no. Distinto de no contestar: aquí se sabe que no se aplicó.
var ErrRejected = errors.New("SNMP: el equipo rechazó la escritura")

// ErrSinPermiso: lo rechazó porque no está en su vista de escritura.
var ErrNoPermission = fmt.Errorf("%w: sin permiso", ErrRejected)

// Valor de un OID: Entero si es número; si no, Texto (bytes tal cual).
type Value struct {
	Num   int64
	Text  string
	IsNum bool
}

func convert(p gosnmp.SnmpPDU) (Value, bool) {
	switch p.Type {
	case gosnmp.OctetString:
		b, _ := p.Value.([]byte)
		return Value{Text: string(b)}, true
	case gosnmp.Integer, gosnmp.Counter32, gosnmp.Gauge32, gosnmp.TimeTicks, gosnmp.Counter64, gosnmp.Uinteger32:
		return Value{Num: gosnmp.ToBigInt(p.Value).Int64(), IsNum: true}, true
	case gosnmp.IPAddress, gosnmp.ObjectIdentifier:
		s, _ := p.Value.(string)
		return Value{Text: s}, true
	}
	return Value{}, false // NoSuchObject, EndOfMib…
}

// Tabla recorre un OID: sufijo → valor.
func (c *Client) Table(ctx context.Context, oid string) (map[string]Value, error) {
	r := map[string]Value{}
	err := c.with(ctx, func(g *gosnmp.GoSNMP) error {
		return g.BulkWalk(oid, func(p gosnmp.SnmpPDU) error {
			if len(r) >= c.c.MaxRows {
				return fmt.Errorf("la tabla %s pasa de %d filas", oid, c.c.MaxRows)
			}
			if v, serves := convert(p); serves && strings.HasPrefix(p.Name, oid+".") {
				r[p.Name[len(oid)+1:]] = v
			}
			return nil
		})
	})
	return r, err
}

// Leer lee un OID.
func (c *Client) Read(ctx context.Context, oid string) (Value, error) {
	var v Value
	err := c.with(ctx, func(g *gosnmp.GoSNMP) error {
		r, err := g.Get([]string{oid})
		if err != nil {
			return err
		}
		if r.Error != gosnmp.NoError || len(r.Variables) != 1 {
			return fmt.Errorf("sin valor para %s (%s)", oid, r.Error)
		}
		serves := false
		if v, serves = convert(r.Variables[0]); !serves {
			return fmt.Errorf("sin valor para %s", oid)
		}
		return nil
	})
	return v, err
}

// Cambio de un OID. Tipos: entero, texto o IP.
type Change struct {
	OID   string
	Value any // int → INTEGER, string → OCTET STRING, IP → IpAddress
}

// IP es una dirección para un Cambio.
type IP string

// Escribir manda todos los cambios en UNA petición (necesario para crear filas).
func (c *Client) Write(ctx context.Context, changes ...Change) error {
	pdus := make([]gosnmp.SnmpPDU, len(changes))
	for i, x := range changes {
		switch v := x.Value.(type) {
		case int:
			pdus[i] = gosnmp.SnmpPDU{Name: x.OID, Type: gosnmp.Integer, Value: v}
		case string:
			pdus[i] = gosnmp.SnmpPDU{Name: x.OID, Type: gosnmp.OctetString, Value: v}
		case IP:
			pdus[i] = gosnmp.SnmpPDU{Name: x.OID, Type: gosnmp.IPAddress, Value: string(v)}
		default:
			return fmt.Errorf("SNMP: tipo %T no soportado", v)
		}
	}
	var not error
	err := c.with(ctx, func(g *gosnmp.GoSNMP) error {
		g.Retries = 0 // un SET sin respuesta no se reenvía: el segundo caería sobre lo ya hecho
		defer func() { g.Retries = 1 }()
		r, err := g.Set(pdus)
		if err == nil && r.Error != gosnmp.NoError {
			not = fmt.Errorf("%w: %s", ErrRejected, r.Error)
			switch r.Error {
			case gosnmp.NoAccess, gosnmp.NotWritable, gosnmp.AuthorizationError:
				not = fmt.Errorf("%w: %s", ErrNoPermission, r.Error)
			}
		}
		return err
	})
	return errors.Join(err, not)
}

// Ultimo número de un sufijo «1.10» → 10.
func Last(suffix string) int {
	n, _ := strconv.Atoi(suffix[strings.LastIndex(suffix, ".")+1:])
	return n
}
