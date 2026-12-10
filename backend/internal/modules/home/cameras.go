package home

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/logging"
	"tonatiuh/backend/internal/onvif"
	"tonatiuh/backend/internal/reading"
)

// Credential of a camera.
type Credential struct {
	User     string `json:"user"`
	Password string `json:"password"`
}

// Store keeps the cameras' passwords: one 0600 file per device. They are written once and never shown again.
type Store struct{ Folder string }

// Set saves a device's credential.
func (a Store) Set(device string, c Credential) error {
	if !ids.Valid(device) {
		return errors.New("invalid device")
	}
	if err := os.MkdirAll(a.Folder, 0o700); err != nil {
		return err
	}
	j, err := json.Marshal(c)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(a.Folder, ".new-")
	if err != nil {
		return err
	}
	_, err = f.Write(j)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	return os.Rename(f.Name(), filepath.Join(a.Folder, device+".json"))
}

func (a Store) read(device string) (c Credential, err error) {
	if !ids.Valid(device) {
		return c, errors.New("invalid device")
	}
	d, err := os.ReadFile(filepath.Join(a.Folder, device+".json"))
	if err == nil {
		err = json.Unmarshal(d, &c)
	}
	return c, err
}

// credential of a camera; with NoSecret, none: the saved one was for another address.
func (c *Cameras) credential(x reading.Camera) (Credential, error) {
	if x.NoSecret {
		return Credential{}, os.ErrNotExist
	}
	return c.Store.read(x.Device)
}

// Cameras keeps go2rtc's streams in line with the inventory (live, without a deploy) and says which ones answer.
type Cameras struct {
	API     string // http://127.0.0.1:1984
	Store   Store
	H       *http.Client
	Touch   func(ctx context.Context, ip string, port int) (time.Duration, error)
	sources map[string]string // device → rtsp of another go2rtc that already has that camera (coexistence)
	mu      sync.Mutex
	set     map[string]string // stream → URL go2rtc already has

	muONVIF sync.Mutex
	onvif   map[string]*seenOnvif // stream → what its ONVIF camera said last
}

// seenOnvif: the video URL an ONVIF camera gave, without the password, and what data it was asked with.
type seenOnvif struct {
	keyName string // ip|port|profile|credential: if it changes, it is asked again
	uri     string // empty if it failed
	when    time.Time
	version *reading.Version // to be sent with the next reading
}

const (
	currentOnvif = 6 * time.Hour // like the switch versions
	retryOnvif   = time.Minute   // a failed one is asked again on the next reading
)

// limitOnvif: the longest an ONVIF camera is waited for; all at once, so a down one doesn't hold up the others.
var limitOnvif = 8 * time.Second

var validSource = regexp.MustCompile(`^rtsp://([0-9.]+:[0-9]+)/[A-Za-z0-9_.-]+$`)

// NewCameras: api is «unix:/path/to/socket» or an http URL. sources (device → URL) are the cameras taken from another go2rtc on the LAN or on
// this same machine instead of opening another connection to them: without credentials, and the error doesn't repeat the URL in case it carries them.
func NewCameras(api string, a Store, sources map[string]string, h *http.Client, touch func(context.Context, string, int) (time.Duration, error)) (*Cameras, error) {
	for e, u := range sources {
		m := validSource.FindStringSubmatch(u)
		if !ids.Valid(e) || m == nil {
			return nil, errors.New("cameraSources: device id → rtsp://IP:port/stream, without user or password")
		}
		if d, err := netip.ParseAddrPort(m[1]); err != nil || d.Port() == 0 || !(d.Addr().IsPrivate() || d.Addr().IsLoopback()) {
			return nil, fmt.Errorf("cameraSources: the one for %s is not a private IP with a port", e)
		}
	}
	if s, es := strings.CutPrefix(api, "unix:"); es {
		h = &http.Client{Timeout: h.Timeout, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", s)
		}}}
		api = "http://go2rtc"
	}
	return &Cameras{API: api, Store: a, H: h, Touch: touch, sources: sources}, nil
}

func source(c reading.Camera, k Credential) string {
	u := url.URL{Scheme: "rtsp", User: url.UserPassword(k.User, k.Password), Host: c.IP + ":554"}
	if c.Type == "rtsp" { // its path and its port (without one, 554)
		u.Host = net.JoinHostPort(c.IP, strconv.Itoa(cmp.Or(c.Port, 554)))
		r, err := url.Parse(c.Path)
		if err != nil {
			return ""
		}
		u.Path, u.RawPath, u.RawQuery = r.Path, r.RawPath, r.RawQuery
		return u.String()
	}
	if c.Type == "dahua" {
		u.Path, u.RawQuery = "/cam/realmonitor", fmt.Sprintf("channel=%d&subtype=1", c.Channel)
	} else {
		u.Path = "/stream2"
	}
	return u.String()
}

type setStream struct {
	Producers []struct {
		Media []string `json:"medias"`
	} `json:"producers"`
}

// wants says which streams there should be. A camera with neither a source nor a password isn't set. ONVIF ones are asked only if ask (on read,
// not on every pass), and only if their URL is old or something changed; a failing one is left without a stream and doesn't get in the way.
func (c *Cameras) wants(ctx context.Context, o reading.Orders, ask bool) (map[string]string, error) {
	if ask {
		c.askAll(ctx, o)
	}
	r := map[string]string{}
	for _, x := range o.Cameras {
		if u := c.sources[x.Device]; u != "" && x.Type == "tapo" { // a source is a single picture: a DVR's channels go direct
			r[x.Stream] = u
		} else if k, err := c.credential(x); err == nil && x.Type == "onvif" {
			if u := c.fromONVIF(x, k); u != "" {
				r[x.Stream] = u
			}
		} else if err == nil {
			if u := source(x, k); u != "" {
				r[x.Stream] = u
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("cameras: unreadable password")
		}
	}
	return r, nil
}

// match adds what is missing and, if all, changes what differs and removes what is extra. Neither the list nor setting a stream opens a connection to the camera.
func (c *Cameras) match(ctx context.Context, want map[string]string, all bool) (there map[string]setStream, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ask(ctx, http.MethodGet, nil, &there); err != nil {
		return nil, err
	}
	if c.set == nil {
		c.set = map[string]string{}
	}
	for _, f := range slices.Sorted(maps.Keys(want)) {
		if _, esta := there[f]; !esta || (all && c.set[f] != want[f]) {
			if err := c.ask(ctx, http.MethodPut, url.Values{"name": {f}, "src": {want[f]}}, nil); err != nil {
				return nil, err
			}
			c.set[f] = want[f]
		}
	}
	if !all {
		return there, nil
	}
	for f := range c.set { // only what this module set is removed
		if _, continues := want[f]; !continues {
			if _, esta := there[f]; esta { // if go2rtc restarted it no longer has it
				if err := c.ask(ctx, http.MethodDelete, url.Values{"src": {f}}, nil); err != nil {
					return nil, err
				}
			}
			delete(c.set, f)
		}
	}
	return there, nil
}

// Watch restores every 15 s, also in shadow, what go2rtc lost when it restarted. It delivers nothing: Read reports the failures.
func (c *Cameras) Watch(ctx context.Context, orders func() reading.Orders, _ func(any, error)) error {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			c.Restore(ctx, orders())
		}
	}
}

// Restore asks for the stream list and adds the missing ones; changing and removing is Read's job.
func (c *Cameras) Restore(ctx context.Context, o reading.Orders) {
	if len(o.Cameras) == 0 {
		return
	}
	if want, err := c.wants(ctx, o, false); err == nil {
		cx, end := context.WithTimeout(ctx, 10*time.Second)
		defer end()
		_, _ = c.match(cx, want, false)
	}
}

// Read matches the streams and returns each camera's state.
func (c *Cameras) Read(ctx context.Context, o reading.Orders) (any, error) {
	want, err := c.wants(ctx, o, true)
	if err != nil {
		return nil, err
	}
	there, err := c.match(ctx, want, true)
	if err != nil {
		return nil, err
	}
	r := []reading.CameraData{}
	for _, x := range o.Cameras {
		// go2rtc connects only if someone is watching: whether the camera is alive is learned by touching its video port
		_, err := c.Touch(ctx, x.IP, videoPort(x, want[x.Stream]))
		d := reading.CameraData{Stream: x.Stream, OK: err == nil && want[x.Stream] != "", Version: c.versionONVIF(x.Stream)}
		for _, p := range there[x.Stream].Producers {
			for _, m := range p.Media { // «video, recvonly, H264»
				if t := strings.Split(m, ", "); len(t) == 3 && t[0] == "video" {
					d.Codec = strings.ToLower(t[2])
				}
			}
		}
		r = append(r, d)
	}
	return r, nil
}

func (c *Cameras) ask(ctx context.Context, method string, q url.Values, destination any) error {
	u := c.API + "/api/streams"
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	p, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return errors.New("go2rtc: invalid request") // the URL carries the password: never in the error
	}
	r, err := c.H.Do(p)
	if err != nil {
		return errors.New("go2rtc isn't responding")
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return fmt.Errorf("go2rtc: replied %d", r.StatusCode)
	}
	if destination == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(destination); err != nil {
		return errors.New("go2rtc: unreadable reply")
	}
	return nil
}

// videoPort: the one in its URL (rtsp or onvif), or the usual 554.
func videoPort(x reading.Camera, u string) int {
	if x.Type == "rtsp" && x.Port != 0 {
		return x.Port
	}
	if p, err := url.Parse(u); err == nil && x.Type == "onvif" && p.Port() != "" {
		if n, err := strconv.Atoi(p.Port()); err == nil {
			return n
		}
	}
	return 554
}

// onvifKey: what it was asked with; if it changes, it is asked again.
func onvifKey(x reading.Camera, k Credential) string {
	h := sha256.Sum256([]byte(k.User + "\x00" + k.Password))
	return strings.Join([]string{x.IP, strconv.Itoa(x.Port), x.Profile, hex.EncodeToString(h[:8])}, "|")
}

// askAll asks the ONVIF cameras whose URL is old or changed, all at once; each with its own limit.
func (c *Cameras) askAll(ctx context.Context, o reading.Orders) {
	var wg sync.WaitGroup
	now := time.Now()
	for _, x := range o.Cameras {
		if x.Type != "onvif" {
			continue
		}
		k, err := c.credential(x)
		if err != nil {
			continue
		}
		keyName := onvifKey(x, k)
		c.muONVIF.Lock()
		if c.onvif == nil {
			c.onvif = map[string]*seenOnvif{}
		}
		v := c.onvif[x.Stream]
		current := v != nil && v.keyName == keyName && (v.uri != "" && now.Sub(v.when) < currentOnvif || v.uri == "" && now.Sub(v.when) < retryOnvif)
		c.muONVIF.Unlock()
		if current {
			continue
		}
		wg.Go(func() {
			v := c.askONVIF(ctx, x, k, keyName)
			c.muONVIF.Lock()
			c.onvif[x.Stream] = v
			c.muONVIF.Unlock()
		})
	}
	wg.Wait()
}

// fromONVIF: an ONVIF camera's video URL, with its password; empty if unknown or it was asked with other data.
func (c *Cameras) fromONVIF(x reading.Camera, k Credential) string {
	c.muONVIF.Lock()
	v := c.onvif[x.Stream]
	c.muONVIF.Unlock()
	if v == nil || v.keyName != onvifKey(x, k) || v.uri == "" {
		return ""
	}
	u, err := url.Parse(v.uri)
	if err != nil {
		return ""
	}
	u.User = url.UserPassword(k.User, k.Password)
	return u.String()
}

func (c *Cameras) askONVIF(ctx context.Context, x reading.Camera, k Credential, keyName string) *seenOnvif {
	ctx, end := context.WithTimeout(ctx, limitOnvif)
	defer end()
	cl := &onvif.Client{IP: x.IP, Port: x.Port, User: k.User, Password: logging.Secret(k.Password), Now: time.Now, Ports: TestPorts, // the same as when testing
		H: &http.Client{Timeout: limitOnvif, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	v := &seenOnvif{keyName: keyName, when: time.Now()}
	l, err := cl.Profiles(ctx)
	if err != nil {
		return v
	}
	var req *string
	if x.Profile != "" {
		req = &x.Profile
	}
	p, ok := onvif.Choose(l, req)
	if !ok {
		return v
	}
	if v.uri, err = cl.URI(ctx, p.Token); err != nil {
		v.uri = ""
		return v
	}
	if i, err := cl.Info(ctx); err == nil {
		x := reading.Version{IP: x.IP, Model: reading.FromDevice(i.Model), Version: reading.FromDevice(i.Version), Serial: reading.FromDevice(i.Serial), Source: reading.ByONVIF, Read: time.Now().UTC()}
		if !x.Empty() {
			v.version = &x
		}
	}
	return v
}

// versionONVIF: what its camera said the last time it was asked, once only.
func (c *Cameras) versionONVIF(stream string) *reading.Version {
	c.muONVIF.Lock()
	defer c.muONVIF.Unlock()
	v := c.onvif[stream]
	if v == nil || v.version == nil {
		return nil
	}
	r := v.version
	v.version = nil
	return r
}
