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

	"tonatiuh/backend/internal/registro"
)

// Config de acceso a un equipo.
type Config struct {
	Host, Usuario string
	Auth, Priv    registro.Secreto
	Puerto        uint16        // 0 = 161
	Espera        time.Duration // por intento; 0 = 5 s
	MaxFilas      int           // tope por tabla; 0 = 5000
}

// Cliente de un equipo. Una petición a la vez.
type Cliente struct {
	c  Config
	mu sync.Mutex
	g  *gosnmp.GoSNMP
}

// Nuevo no toca la red: conecta al primer uso.
func Nuevo(c Config) (*Cliente, error) {
	if c.Host == "" || c.Usuario == "" || len(c.Auth.Valor()) < 8 || len(c.Priv.Valor()) < 8 {
		return nil, errors.New("SNMP: faltan host, usuario o contraseñas (8 caracteres o más)")
	}
	if c.Puerto == 0 {
		c.Puerto = 161
	}
	if c.Espera == 0 {
		c.Espera = 5 * time.Second
	}
	if c.MaxFilas == 0 {
		c.MaxFilas = 5000
	}
	return &Cliente{c: c}, nil
}

func (c *Cliente) conexion(ctx context.Context) (*gosnmp.GoSNMP, error) {
	if c.g == nil {
		g := &gosnmp.GoSNMP{Target: c.c.Host, Port: c.c.Puerto, Version: gosnmp.Version3, Timeout: c.c.Espera, Retries: 1, MaxRepetitions: 25, MaxOids: 60,
			SecurityModel: gosnmp.UserSecurityModel, MsgFlags: gosnmp.AuthPriv, SecurityParameters: &gosnmp.UsmSecurityParameters{UserName: c.c.Usuario,
				AuthenticationProtocol: gosnmp.SHA, AuthenticationPassphrase: c.c.Auth.Valor(), PrivacyProtocol: gosnmp.AES, PrivacyPassphrase: c.c.Priv.Valor()}}
		if err := g.ConnectIPv4(); err != nil {
			return nil, limpio(err)
		}
		c.g = g
	}
	c.g.Context = ctx
	return c.g, nil
}

// con da la conexión a f y la tira si algo falla: el siguiente intento negocia de nuevo (el equipo pudo reiniciarse).
func (c *Cliente) con(ctx context.Context, f func(*gosnmp.GoSNMP) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	g, err := c.conexion(ctx)
	if err == nil {
		err = f(g)
	}
	if err != nil {
		c.cerrar()
		return limpio(err)
	}
	return nil
}

func (c *Cliente) cerrar() {
	if c.g != nil && c.g.Conn != nil {
		_ = c.g.Conn.Close()
	}
	c.g = nil
}

// Cerrar suelta la conexión.
func (c *Cliente) Cerrar() { c.mu.Lock(); c.cerrar(); c.mu.Unlock() }

func limpio(err error) error {
	t := err.Error()
	if len(t) > 160 {
		t = t[:160]
	}
	return fmt.Errorf("SNMP: %s", t)
}

// ErrRechazado: el equipo contestó que no. Distinto de no contestar: aquí se sabe que no se aplicó.
var ErrRechazado = errors.New("SNMP: el equipo rechazó la escritura")

// ErrSinPermiso: lo rechazó porque no está en su vista de escritura.
var ErrSinPermiso = fmt.Errorf("%w: sin permiso", ErrRechazado)

// Valor de un OID: Entero si es número; si no, Texto (bytes tal cual).
type Valor struct {
	Num   int64
	Texto string
	EsNum bool
}

func convertir(p gosnmp.SnmpPDU) (Valor, bool) {
	switch p.Type {
	case gosnmp.OctetString:
		b, _ := p.Value.([]byte)
		return Valor{Texto: string(b)}, true
	case gosnmp.Integer, gosnmp.Counter32, gosnmp.Gauge32, gosnmp.TimeTicks, gosnmp.Counter64, gosnmp.Uinteger32:
		return Valor{Num: gosnmp.ToBigInt(p.Value).Int64(), EsNum: true}, true
	case gosnmp.IPAddress, gosnmp.ObjectIdentifier:
		s, _ := p.Value.(string)
		return Valor{Texto: s}, true
	}
	return Valor{}, false // NoSuchObject, EndOfMib…
}

// Tabla recorre un OID: sufijo → valor.
func (c *Cliente) Tabla(ctx context.Context, oid string) (map[string]Valor, error) {
	r := map[string]Valor{}
	err := c.con(ctx, func(g *gosnmp.GoSNMP) error {
		return g.BulkWalk(oid, func(p gosnmp.SnmpPDU) error {
			if len(r) >= c.c.MaxFilas {
				return fmt.Errorf("la tabla %s pasa de %d filas", oid, c.c.MaxFilas)
			}
			if v, sirve := convertir(p); sirve && strings.HasPrefix(p.Name, oid+".") {
				r[p.Name[len(oid)+1:]] = v
			}
			return nil
		})
	})
	return r, err
}

// Leer lee un OID.
func (c *Cliente) Leer(ctx context.Context, oid string) (Valor, error) {
	var v Valor
	err := c.con(ctx, func(g *gosnmp.GoSNMP) error {
		r, err := g.Get([]string{oid})
		if err != nil {
			return err
		}
		if r.Error != gosnmp.NoError || len(r.Variables) != 1 {
			return fmt.Errorf("sin valor para %s (%s)", oid, r.Error)
		}
		sirve := false
		if v, sirve = convertir(r.Variables[0]); !sirve {
			return fmt.Errorf("sin valor para %s", oid)
		}
		return nil
	})
	return v, err
}

// Cambio de un OID. Tipos: entero, texto o IP.
type Cambio struct {
	OID   string
	Valor any // int → INTEGER, string → OCTET STRING, IP → IpAddress
}

// IP es una dirección para un Cambio.
type IP string

// Escribir manda todos los cambios en UNA petición (necesario para crear filas).
func (c *Cliente) Escribir(ctx context.Context, cambios ...Cambio) error {
	pdus := make([]gosnmp.SnmpPDU, len(cambios))
	for i, x := range cambios {
		switch v := x.Valor.(type) {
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
	var no error
	err := c.con(ctx, func(g *gosnmp.GoSNMP) error {
		g.Retries = 0 // un SET sin respuesta no se reenvía: el segundo caería sobre lo ya hecho
		defer func() { g.Retries = 1 }()
		r, err := g.Set(pdus)
		if err == nil && r.Error != gosnmp.NoError {
			no = fmt.Errorf("%w: %s", ErrRechazado, r.Error)
			switch r.Error {
			case gosnmp.NoAccess, gosnmp.NotWritable, gosnmp.AuthorizationError:
				no = fmt.Errorf("%w: %s", ErrSinPermiso, r.Error)
			}
		}
		return err
	})
	return errors.Join(err, no)
}

// Ultimo número de un sufijo «1.10» → 10.
func Ultimo(sufijo string) int {
	n, _ := strconv.Atoi(sufijo[strings.LastIndex(sufijo, ".")+1:])
	return n
}
