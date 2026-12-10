// discovery: the only container on the host network (network_mode: host, no extra capabilities, read-only filesystem): it reads the
// kernel's ARP table and sends ordinary datagrams, nothing raw. It sees the house network
// without a switch or a controller (ARP, mDNS, SSDP and WS-Discovery) and hands it to the collector over a Unix socket. It only looks; it
// never writes to a device. If the host has no avahi, it announces tonatiuh.local over mDNS.
//
//	discovery -config /etc/tonatiuh/discovery.json
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"time"

	"tonatiuh/backend/internal/bootstrap"
	"tonatiuh/backend/internal/discover"
	"tonatiuh/backend/internal/logging"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/wsd"
)

type config struct {
	Socket   string `json:"socket"`    // /run/discovery/discovery.sock; the collector reads it
	WSD      string `json:"wsd"`       // folder shared with the collector: wsd.json and the «request» file
	Announce string `json:"announce"`  // «tonatiuh.local» if the host has no avahi (the installer decides); empty, nothing is announced
	EveryS   int    `json:"intervalS"` // how often a round runs; 0, 60
}

var (
	mdns = netip.MustParseAddrPort("224.0.0.251:5353")
	ssdp = netip.MustParseAddrPort("239.255.255.250:1900")
)

func main() {
	log := logging.New(os.Stderr, slog.LevelInfo, "discovery")
	slog.SetDefault(log)
	rpath := flag.String("config", "/etc/tonatiuh/discovery.json", "configuration")
	flag.Parse()
	if err := run(*rpath, log); err != nil {
		log.Error("discovery stopped", "error", err)
		os.Exit(1)
	}
}

func run(rpath string, log *slog.Logger) error {
	var c config
	if err := bootstrap.ReadConfig(rpath, &c); err != nil {
		return err
	}
	if c.Socket == "" {
		return errors.New("incomplete configuration: socket is required")
	}
	every := time.Duration(max(c.EveryS, 60)) * time.Second
	ctx, end := bootstrap.Context()
	defer end()
	l, err := listen(c.Socket)
	if err != nil {
		return err
	}
	e := &state{}
	var wg sync.WaitGroup
	wg.Go(func() {
		bootstrap.Every(ctx, log, "round", every, func(ctx context.Context) error {
			l, network, err := round(ctx)
			if err == nil {
				e.set(l, network, gateway())
			}
			return err
		})
	})
	if c.WSD != "" {
		last := time.Time{}
		wg.Go(func() {
			bootstrap.Every(ctx, log, "ws-discovery", time.Second, func(ctx context.Context) error {
				if time.Since(last) >= 5*time.Minute { // every 5 min, besides whenever someone asks
					os.WriteFile(filepath.Join(c.WSD, wsd.Request), nil, 0o660)
					last = time.Now()
				}
				return serveRequest(ctx, c.WSD, askWSD)
			})
		})
	}
	if c.Announce != "" {
		wg.Go(func() {
			if err := announce(ctx, c.Announce); err != nil && ctx.Err() == nil {
				log.Error("announce", "name", c.Announce, "error", err)
			}
		})
	}
	log.Info("listening", "socket", c.Socket, "announce", c.Announce, "version", bootstrap.Version)
	err = bootstrap.Serve(ctx, l, e, 10*time.Second)
	end()
	wg.Wait()
	return err
}

// state: the last round.
type state struct {
	mu      sync.Mutex
	l       []discover.Device
	network netip.Prefix // the real subnet of the default route
	gateway netip.Addr   // its gateway
}

func (e *state) set(l []discover.Device, network netip.Prefix, gateway netip.Addr) {
	e.mu.Lock()
	e.l, e.network, e.gateway = l, network, gateway
	e.mu.Unlock()
}

// ServeHTTP: GET /observed, the last thing seen.
func (e *state) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/observed" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	e.mu.Lock()
	x := reading.ObservedData{Devices: []reading.Observed{}}
	if e.network.IsValid() {
		x.Network = e.network.String()
	}
	if e.gateway.IsValid() {
		x.Gateway = e.gateway.String()
	}
	for _, q := range e.l {
		x.Devices = append(x.Devices, reading.Observed{IP: q.IP, MAC: q.MAC, Name: q.Name})
	}
	e.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(x)
}

// listen on the socket, 0660: the collector reads it through its group.
func listen(rpath string) (net.Listener, error) {
	_ = os.Remove(rpath)
	l, err := net.Listen("unix", rpath)
	if err != nil {
		return nil, err
	}
	return l, os.Chmod(rpath, 0o660)
}

// subnet of the house: what is swept, the real subnet and our own IP in it.
func subnet() (sweep, real netip.Prefix, own netip.Addr, err error) {
	f, err := os.Open("/proc/net/route")
	if err != nil {
		return
	}
	defer f.Close()
	is, err := net.Interfaces()
	if err != nil {
		return
	}
	var l []discover.Interface
	for _, i := range is {
		as, _ := i.Addrs()
		for _, a := range as {
			if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Is4() {
				l = append(l, discover.Interface{Name: i.Name, Network: p})
			}
		}
	}
	if sweep, real, err = discover.Subnet(f, l); err != nil {
		return
	}
	for _, x := range l {
		if real.Contains(x.Network.Addr()) {
			return sweep, real, x.Network.Addr(), nil
		}
	}
	return sweep, real, own, errors.New("no own IP in the subnet")
}

// round: sweep (a datagram to each address makes the kernel ask over ARP), ask over mDNS and SSDP, and read the ARP table.
func round(ctx context.Context) ([]discover.Device, netip.Prefix, error) {
	p, real, own, err := subnet()
	if err != nil {
		return nil, real, err
	}
	for _, a := range discover.Addresses(p, real, own) {
		if c, err := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(netip.AddrPortFrom(a, 9))); err == nil { // discard: nobody answers
			_, _ = c.Write([]byte{0})
			c.Close()
		}
		if ctx.Err() != nil {
			return nil, real, ctx.Err()
		}
	}
	names := map[string]string{}
	ask(ctx, mdns, discover.Question(), func(b []byte, de netip.Addr) { discover.MDNSNames(b, de, names) })
	ask(ctx, ssdp, discover.MSearch, func([]byte, netip.Addr) {}) // whoever answers ends up in the ARP table
	f, err := os.Open("/proc/net/arp")
	if err != nil {
		return nil, real, err
	}
	defer f.Close()
	var r []discover.Device
	for _, e := range discover.ReadARP(f) {
		if a, err := netip.ParseAddr(e.IP); err == nil && real.Contains(a) {
			e.Name = names[e.IP]
			r = append(r, e)
		}
	}
	return r, real, nil
}

// ask over multicast and listen 2 s for the answers that reach this port.
func ask(ctx context.Context, a netip.AddrPort, m []byte, listen func([]byte, netip.Addr)) {
	c, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return
	}
	defer c.Close()
	if _, err := c.WriteToUDPAddrPort(m, a); err != nil {
		return
	}
	end := time.Now().Add(2 * time.Second)
	if t, ok := ctx.Deadline(); ok && t.Before(end) {
		end = t
	}
	_ = c.SetReadDeadline(end)
	b := make([]byte, 9000)
	for {
		n, de, err := c.ReadFromUDPAddrPort(b)
		if err != nil {
			return
		}
		listen(b[:n], de.Addr().Unmap())
	}
}

// askWSD on the house subnet.
func askWSD(ctx context.Context) (wsd.Result, error) {
	_, real, _, err := subnet()
	if err != nil {
		return wsd.Result{}, err
	}
	return wsd.Ask(ctx, wsd.Options{LAN: []netip.Prefix{real}})
}

// serveRequest: if the collector left «request», ask and leave wsd.json (what /cameras/discovered reads).
func serveRequest(ctx context.Context, folder string, ask func(context.Context) (wsd.Result, error)) error {
	req := filepath.Join(folder, wsd.Request)
	if _, err := os.Stat(req); err != nil {
		return nil
	}
	r, err := ask(ctx)
	if err != nil {
		return err
	}
	return errors.Join(wsd.Write(folder, r), os.Remove(req))
}

// announce the name over mDNS: answer whoever asks for it with our own IP on the house network.
func announce(ctx context.Context, name string) error {
	c, err := net.ListenMulticastUDP("udp4", nil, net.UDPAddrFromAddrPort(mdns))
	if err != nil {
		return err
	}
	go func() { <-ctx.Done(); c.Close() }()
	b := make([]byte, 9000)
	x := &discover.Responder{Name: name, Now: time.Now, IP: func() (netip.Addr, error) { _, _, ip, err := subnet(); return ip, err }}
	for {
		n, _, err := c.ReadFromUDPAddrPort(b)
		if err != nil {
			return err
		}
		if r, ok := x.Answer(b[:n]); ok {
			_, _ = c.WriteToUDPAddrPort(r, mdns)
		}
	}
}

// gateway of the default route; without one, the zero address.
func gateway() netip.Addr {
	f, err := os.Open("/proc/net/route")
	if err != nil {
		return netip.Addr{}
	}
	defer f.Close()
	p, _ := discover.Gateway(f)
	return p
}
