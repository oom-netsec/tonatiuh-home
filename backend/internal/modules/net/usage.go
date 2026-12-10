package net

import (
	"bufio"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"

	"tonatiuh/backend/internal/reading"
)

const wanService = "urn:schemas-upnp-org:service:WANCommonInterfaceConfig:1"

// Usage reads the modem's byte counters over UPnP. It only queries: it never opens ports or changes anything.
type Usage struct {
	Modem       string // IP: any address the modem announces outside it is ignored
	Description string // URL of its description; if empty or failing, SSDP is asked
	H           *http.Client
	now         func() time.Time

	discover      func(ctx context.Context, destination string) (string, error)
	control       string
	entrance, out uint32
	when          time.Time
}

// NewUsage returns the modem's usage reader.
func NewUsage(modem, description string, h *http.Client, now func() time.Time) *Usage {
	x := *h
	x.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse } // only the modem, and only what was asked of it
	return &Usage{Modem: modem, Description: description, H: &x, now: now, discover: ssdp}
}

// Read the rate since the previous reading. The first one only takes the starting point.
func (c *Usage) Read(ctx context.Context, _ reading.Orders) (any, error) {
	if c.control == "" {
		if err := c.find(ctx); err != nil {
			return nil, err
		}
	}
	e, err1 := c.counter(ctx, "GetTotalBytesReceived", "NewTotalBytesReceived")
	s, err2 := c.counter(ctx, "GetTotalBytesSent", "NewTotalBytesSent")
	if err := errors.Join(err1, err2); err != nil {
		c.control = "" // the modem may have restarted with another address
		c.when = time.Time{}
		return nil, err
	}
	t := c.now()
	eBefore, beforeS, seg := c.entrance, c.out, t.Sub(c.when).Seconds()
	first := c.when.IsZero()
	c.entrance, c.out, c.when = e, s, t
	if first || seg <= 0 {
		return nil, nil
	}
	if restart(eBefore, e) || restart(beforeS, s) { // the modem reset its counters: that stretch has no data
		return nil, nil
	}
	d := reading.UsageData{DownloadBps: float64(e-eBefore) * 8 / seg, UploadBps: float64(s-beforeS) * 8 / seg}
	if d.DownloadBps > 2e9 || d.UploadBps > 2e9 { // the modem reset its counters
		return nil, nil
	}
	return d, nil
}

// restart: the counter went down and the previous value was not in the last eighth of the 32 bits, where a wraparound is expected.
// A wraparound (uint32) comes out right in the subtraction.
func restart(before, now uint32) bool {
	return now < before && before < math.MaxUint32-math.MaxUint32/8
}

var fromRehearsal = netip.MustParsePrefix("192.0.2.0/24") // RFC 5737: exists on no network; the rehearsals use it

func (c *Usage) own(u string) (*url.URL, error) {
	x, err := url.Parse(u)
	if err != nil || x.Scheme != "http" || x.Hostname() != c.Modem {
		return nil, fmt.Errorf("UPnP: address not on the modem")
	}
	if ip, err := netip.ParseAddr(x.Hostname()); err != nil || !ip.IsPrivate() && !ip.IsLoopback() && !fromRehearsal.Contains(ip) {
		return nil, fmt.Errorf("UPnP: the modem is not on the home network")
	}
	return x, nil
}

func (c *Usage) find(ctx context.Context) error {
	var bad error
	if c.Description != "" {
		if bad = c.describe(ctx, c.Description); bad == nil {
			return nil
		}
	}
	// The modem answers from another port: behind a NAT (the container) that reply doesn't come back.
	desc, err := c.discover(ctx, net.JoinHostPort(c.Modem, "1900"))
	if err == nil {
		err = c.describe(ctx, desc)
	}
	if err != nil {
		return errors.Join(bad, err)
	}
	return nil
}

func (c *Usage) describe(ctx context.Context, desc string) error {
	base, err := c.own(desc)
	if err != nil {
		return err
	}
	d, err := c.lower(ctx, http.MethodGet, base.String(), "", nil)
	if err != nil {
		return err
	}
	x := xml.NewDecoder(bytes.NewReader(d))
	var typ, rpath string
	for {
		t, err := x.Token()
		if errors.Is(err, io.EOF) {
			return errors.New("UPnP: the modem offers no counters")
		}
		if err != nil {
			return errors.New("UPnP: unreadable description")
		}
		switch e := t.(type) {
		case xml.StartElement:
			switch e.Name.Local {
			case "service":
				typ, rpath = "", ""
			case "serviceType":
				_ = x.DecodeElement(&typ, &e)
			case "controlURL":
				_ = x.DecodeElement(&rpath, &e)
			}
		case xml.EndElement:
			if e.Name.Local == "service" && strings.TrimSpace(typ) == wanService {
				r, err := url.Parse(strings.TrimSpace(rpath))
				if err != nil {
					return errors.New("UPnP: unreadable address")
				}
				u, err := c.own(base.ResolveReference(r).String())
				if err != nil {
					return err
				}
				c.control = u.String()
				return nil
			}
		}
	}
}

func (c *Usage) counter(ctx context.Context, action, field string) (uint32, error) {
	body := `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:` +
		action + ` xmlns:u="` + wanService + `"/></s:Body></s:Envelope>`
	d, err := c.lower(ctx, http.MethodPost, c.control, wanService+"#"+action, []byte(body))
	if err != nil {
		return 0, err
	}
	x := xml.NewDecoder(bytes.NewReader(d))
	for {
		t, err := x.Token()
		if err != nil {
			return 0, fmt.Errorf("UPnP: reply without %s", field)
		}
		if e, es := t.(xml.StartElement); es && e.Name.Local == field {
			var v string
			if err := x.DecodeElement(&v, &e); err != nil {
				return 0, fmt.Errorf("UPnP: unreadable reply")
			}
			n, err := strconv.ParseUint(strings.TrimSpace(v), 10, 64)
			return uint32(n), err
		}
	}
}

func (c *Usage) lower(ctx context.Context, method, u, action string, body []byte) ([]byte, error) {
	return c.ask(ctx, method, u, action, body, false)
}

func (c *Usage) ask(ctx context.Context, method, u, action string, body []byte, other bool) ([]byte, error) {
	p, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	p.Close = true // the modem closes early the connection that was going to be reused
	if action != "" {
		p.Header.Set("SOAPAction", `"`+action+`"`)
		p.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	}
	r, err := c.H.Do(p)
	if err != nil && !other && (errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET)) {
		return c.ask(ctx, method, u, action, body, true) // they are only reads: repeating them changes nothing
	}
	if err != nil {
		return nil, fmt.Errorf("UPnP: %w", err)
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("UPnP: replied %d", r.StatusCode)
	}
	return io.ReadAll(io.LimitReader(r.Body, 256<<10))
}

// ssdp asks only the modem (not by multicast) where its description is.
func ssdp(ctx context.Context, destination string) (string, error) {
	var d net.Dialer
	c, err := d.DialContext(ctx, "udp4", destination)
	if err != nil {
		return "", err
	}
	defer c.Close()
	bound, there := ctx.Deadline()
	if t := time.Now().Add(3 * time.Second); !there || t.Before(bound) {
		bound = t
	}
	if err := c.SetDeadline(bound); err != nil {
		return "", err
	}
	if _, err := io.WriteString(c, "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 1\r\nST: urn:schemas-upnp-org:device:InternetGatewayDevice:1\r\n\r\n"); err != nil {
		return "", err
	}
	b := make([]byte, 2048)
	n, err := c.Read(b)
	if err != nil {
		return "", fmt.Errorf("UPnP: the modem didn't answer: %w", err)
	}
	r, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(b[:n])), nil)
	if err != nil {
		return "", errors.New("UPnP: unreadable reply")
	}
	_ = r.Body.Close()
	return r.Header.Get("Location"), nil
}
