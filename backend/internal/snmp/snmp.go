// Package snmp is the SNMPv3 client (SHA/AES, authPriv) of the collector and the executor, with simple values: integers and strings.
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

// Config to reach a device.
type Config struct {
	Host, User string
	Auth, Priv logging.Secret
	Community  logging.Secret // v2c instead of v3: read only (Write refuses)
	SHA256     bool           // v3 authentication with SHA-256 instead of SHA-1
	DES        bool           // v3 privacy with DES instead of AES: weak, only for a switch without AES, and only when asked for
	Port       uint16         // 0 = 161
	Wait       time.Duration  // per attempt; 0 = 5 s
	MaxRows    int            // cap per table; 0 = 5000
}

// Client of a device. One request at a time.
type Client struct {
	c  Config
	mu sync.Mutex
	g  *gosnmp.GoSNMP
}

// New does not touch the network: it connects on first use.
func New(c Config) (*Client, error) {
	if c.Community.Value() != "" {
		if c.Host == "" || len(c.Community.Value()) < 8 {
			return nil, errors.New("SNMP v2c: host or community missing (8 characters or more)")
		}
	} else if c.Host == "" || c.User == "" || len(c.Auth.Value()) < 8 || len(c.Priv.Value()) < 8 {
		return nil, errors.New("SNMP: host, user or passwords missing (8 characters or more)")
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
		if c.c.SHA256 {
			g.SecurityParameters.(*gosnmp.UsmSecurityParameters).AuthenticationProtocol = gosnmp.SHA256
		}
		if c.c.DES {
			g.SecurityParameters.(*gosnmp.UsmSecurityParameters).PrivacyProtocol = gosnmp.DES
		}
		if c.c.Community.Value() != "" {
			g.Version, g.Community, g.SecurityModel, g.MsgFlags, g.SecurityParameters = gosnmp.Version2c, c.c.Community.Value(), 0, gosnmp.NoAuthNoPriv, nil
		}
		if err := g.ConnectIPv4(); err != nil {
			return nil, clean(err)
		}
		c.g = g
	}
	c.g.Context = ctx
	return c.g, nil
}

// con hands the connection to f and drops it if anything fails: the next attempt negotiates again (the device may have restarted).
func (c *Client) con(ctx context.Context, f func(*gosnmp.GoSNMP) error) error {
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

// Close releases the connection.
func (c *Client) Close() { c.mu.Lock(); c.closeFn(); c.mu.Unlock() }

func clean(err error) error {
	t := err.Error()
	if len(t) > 160 {
		t = t[:160]
	}
	return fmt.Errorf("SNMP: %s", t)
}

// ErrRejected: the device said no. Not the same as not answering: here it is known that it was not applied.
var ErrRejected = errors.New("SNMP: the device rejected the write")

// ErrNoPermission: rejected because it is not in its write view.
var ErrNoPermission = fmt.Errorf("%w: no permission", ErrRejected)

// Value of an OID: Num if it is a number; otherwise Text (bytes as is).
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

// maxTableBytes: the most one table may hold (names and texts), whatever its rows.
const maxTableBytes = 4 << 20

// Table walks an OID: suffix → value.
func (c *Client) Table(ctx context.Context, oid string) (map[string]Value, error) {
	r, pdus, size := map[string]Value{}, 0, 0
	err := c.con(ctx, func(g *gosnmp.GoSNMP) error {
		return g.BulkWalk(oid, func(p gosnmp.SnmpPDU) error {
			pdus++ // every PDU counts, the ones of a type it does not keep too (audit 0.4, C22)
			if pdus > c.c.MaxRows || len(r) >= c.c.MaxRows {
				return fmt.Errorf("table %s has more than %d rows", oid, c.c.MaxRows)
			}
			if v, serves := convert(p); serves && strings.HasPrefix(p.Name, oid+".") {
				if size += len(p.Name) + len(v.Text) + 8; size > maxTableBytes {
					return fmt.Errorf("table %s is larger than %d KB", oid, maxTableBytes/1024)
				}
				r[p.Name[len(oid)+1:]] = v
			}
			return nil
		})
	})
	return r, err
}

// Read reads an OID.
func (c *Client) Read(ctx context.Context, oid string) (Value, error) {
	var v Value
	err := c.con(ctx, func(g *gosnmp.GoSNMP) error {
		r, err := g.Get([]string{oid})
		if err != nil {
			return err
		}
		if r.Error != gosnmp.NoError || len(r.Variables) != 1 {
			return fmt.Errorf("no value for %s (%s)", oid, r.Error)
		}
		serves := false
		if v, serves = convert(r.Variables[0]); !serves {
			return fmt.Errorf("no value for %s", oid)
		}
		return nil
	})
	return v, err
}

// Change of an OID. Types: integer, string or IP.
type Change struct {
	OID   string
	Value any // int → INTEGER, string → OCTET STRING, IP → IpAddress
}

// IP is an address for a Change.
type IP string

// Write sends all the changes in ONE request (needed to create rows).
func (c *Client) Write(ctx context.Context, changes ...Change) error {
	if c.c.Community.Value() != "" {
		return errors.New("SNMP v2c is only for reading")
	}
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
			return fmt.Errorf("SNMP: type %T not supported", v)
		}
	}
	var no error
	err := c.con(ctx, func(g *gosnmp.GoSNMP) error {
		g.Retries = 0 // a SET without an answer is not resent: the second would land on what was already done
		defer func() { g.Retries = 1 }()
		r, err := g.Set(pdus)
		if err == nil && r.Error != gosnmp.NoError {
			no = fmt.Errorf("%w: %s", ErrRejected, r.Error)
			switch r.Error {
			case gosnmp.NoAccess, gosnmp.NotWritable, gosnmp.AuthorizationError:
				no = fmt.Errorf("%w: %s", ErrNoPermission, r.Error)
			}
		}
		return err
	})
	return errors.Join(err, no)
}

// Last number of a suffix «1.10» → 10.
func Last(suffix string) int {
	n, _ := strconv.Atoi(suffix[strings.LastIndex(suffix, ".")+1:])
	return n
}
