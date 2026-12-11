// webrtc-probe: watches one camera the way Tonatiuh's web app does (frontend/src/lib/cameras/video.ts): go2rtc's WebSocket
// signalling ({type:"webrtc/offer"|"webrtc/answer"|"webrtc/candidate"|"error", value}), recvonly video and audio, then counts
// the RTP packets that arrive. Prints one JSON line; exits 0 only if ICE connected, DTLS finished and packets arrived.
// The edge's certificate is pinned by its SHA-256 (-fingerprint), never left unchecked.
// Usage: webrtc-probe -url 'wss://tonatiuh.local/video/ws?src=…&key=…' -fingerprint <sha256 hex> [-cookie name=value] [-connect host:port]
package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pion/webrtc/v4"
)

type message struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

// Options of one probe. API nil = pion's defaults.
type Options struct {
	URL, Fingerprint, Cookie, Connect string
	Timeout                           time.Duration // until ICE and DTLS are up
	Count                             time.Duration // how long packets are counted once connected
	API                               *webrtc.API
}

// Result is the JSON line.
type Result struct {
	ICE   string `json:"ice"`
	DTLS  bool   `json:"dtls"`
	RTP   int64  `json:"rtp_packets"`
	Codec string `json:"codec"`
	Error string `json:"error,omitempty"`
}

// OK: video really flowed.
func (r Result) OK() bool { return r.ICE == "connected" && r.DTLS && r.RTP > 0 }

var hex64 = regexp.MustCompile(`^[0-9a-f]{64}$`)

// pinned accepts only the certificate with that SHA-256. Chain and name are not checked: the pin is stricter than both.
func pinned(fingerprint string) (*tls.Config, error) {
	want := strings.ToLower(strings.ReplaceAll(fingerprint, ":", ""))
	if !hex64.MatchString(want) {
		return nil, errors.New("-fingerprint: the certificate's SHA-256, 64 hex digits")
	}
	return &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: true, //nolint:gosec // replaced by VerifyConnection below, which Go runs anyway
		VerifyConnection: func(s tls.ConnectionState) error {
			if len(s.PeerCertificates) == 0 {
				return errors.New("no certificate")
			}
			got := sha256.Sum256(s.PeerCertificates[0].Raw)
			if hex.EncodeToString(got[:]) != want {
				return fmt.Errorf("certificate fingerprint %x is not the pinned one", got)
			}
			return nil
		},
	}, nil
}

// Probe connects, signals, and counts. The Result is filled as far as it got, also on error.
func Probe(ctx context.Context, o Options) (r Result, err error) {
	r.ICE = "new"
	t, err := pinned(o.Fingerprint)
	if err != nil {
		return r, err
	}
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	d := websocket.Dialer{TLSClientConfig: t, HandshakeTimeout: o.Timeout}
	if o.Connect != "" { // like curl --resolve: the URL's name still goes in SNI and Host
		d.NetDialContext = func(ctx context.Context, n, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, n, o.Connect)
		}
	}
	h := http.Header{}
	if o.Cookie != "" {
		h.Set("Cookie", o.Cookie)
	}
	ws, resp, err := d.DialContext(ctx, o.URL, h)
	if err != nil {
		if resp != nil {
			err = fmt.Errorf("%w (HTTP %d)", err, resp.StatusCode)
		}
		return r, fmt.Errorf("websocket: %w", err)
	}
	defer ws.Close()
	var wmu sync.Mutex
	send := func(m message) error { wmu.Lock(); defer wmu.Unlock(); return ws.WriteJSON(m) }

	api := o.API
	if api == nil {
		api = webrtc.NewAPI()
	}
	pc, err := api.NewPeerConnection(webrtc.Configuration{BundlePolicy: webrtc.BundlePolicyMaxBundle}) // LAN: no STUN, like the app
	if err != nil {
		return r, err
	}
	defer pc.Close()
	for _, k := range []webrtc.RTPCodecType{webrtc.RTPCodecTypeVideo, webrtc.RTPCodecTypeAudio} {
		if _, err := pc.AddTransceiverFromKind(k, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly}); err != nil {
			return r, err
		}
	}
	var (
		packets atomic.Int64
		mu      sync.Mutex
		codec   string
		ice     = "new"
	)
	up, broken := make(chan struct{}), make(chan error, 1)
	cut := func(err error) { // the first reason wins; later ones (the close on the way out) never block
		select {
		case broken <- err:
		default:
		}
	}
	var once sync.Once
	pc.OnTrack(func(tr *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		mu.Lock()
		if codec == "" || tr.Kind() == webrtc.RTPCodecTypeVideo {
			codec = tr.Codec().MimeType
		}
		mu.Unlock()
		for {
			if _, _, err := tr.ReadRTP(); err != nil {
				return
			}
			packets.Add(1)
		}
	})
	pc.OnICEConnectionStateChange(func(s webrtc.ICEConnectionState) {
		mu.Lock()
		ice = s.String()
		if s == webrtc.ICEConnectionStateCompleted {
			ice = "connected"
		}
		mu.Unlock()
	})
	// «connected» for the peer connection = ICE and DTLS both done
	pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		switch s {
		case webrtc.PeerConnectionStateConnected:
			once.Do(func() { close(up) })
		case webrtc.PeerConnectionStateFailed, webrtc.PeerConnectionStateClosed:
			cut(fmt.Errorf("peer connection %s", s))
		}
	})
	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c != nil {
			_ = send(message{Type: "webrtc/candidate", Value: c.ToJSON().Candidate})
		}
	})
	go func() {
		for {
			var m message
			if err := ws.ReadJSON(&m); err != nil {
				cut(fmt.Errorf("websocket closed: %w", err))
				return
			}
			switch m.Type {
			case "webrtc/answer":
				if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: m.Value}); err != nil {
					cut(fmt.Errorf("answer: %w", err))
					return
				}
			case "webrtc/candidate":
				mid := "0" // as the web app: bundled, the first m-line
				_ = pc.AddICECandidate(webrtc.ICECandidateInit{Candidate: m.Value, SDPMid: &mid})
			case "error":
				cut(fmt.Errorf("go2rtc: %s", m.Value))
				return
			}
		}
	}()
	offer, err := pc.CreateOffer(nil)
	if err == nil {
		err = pc.SetLocalDescription(offer)
	}
	if err == nil {
		err = send(message{Type: "webrtc/offer", Value: offer.SDP})
	}
	if err != nil {
		return r, err
	}
	fill := func() Result {
		mu.Lock()
		defer mu.Unlock()
		dtls := false
		for _, x := range pc.GetTransceivers() { // bundled: they all share the one DTLS transport
			dtls = dtls || x.Receiver().Transport().State() == webrtc.DTLSTransportStateConnected
		}
		return Result{ICE: ice, DTLS: dtls, RTP: packets.Load(), Codec: codec}
	}
	select {
	case <-up:
	case err := <-broken:
		return fill(), err
	case <-ctx.Done():
		return fill(), errors.New("timed out before ICE and DTLS were up")
	}
	select { // counting: a cut after connecting still reports what came
	case <-time.After(o.Count):
	case err := <-broken:
		return fill(), err
	}
	return fill(), nil
}

func main() {
	var o Options
	flag.StringVar(&o.URL, "url", "", "wss URL of the video WebSocket, with its src and key")
	flag.StringVar(&o.Fingerprint, "fingerprint", "", "SHA-256 of the server's certificate (hex, colons allowed)")
	flag.StringVar(&o.Cookie, "cookie", "", "cookie to send, name=value")
	flag.StringVar(&o.Connect, "connect", "", "host:port to connect to instead of the URL's (the URL's name still goes in SNI and Host)")
	flag.DurationVar(&o.Timeout, "timeout", 30*time.Second, "how long to wait for ICE and DTLS")
	flag.DurationVar(&o.Count, "count", 5*time.Second, "how long to count RTP packets once connected")
	flag.Parse()
	if !strings.HasPrefix(o.URL, "wss://") {
		fmt.Fprintln(os.Stderr, "-url: a wss:// URL")
		os.Exit(2)
	}
	r, err := Probe(context.Background(), o)
	if err != nil {
		r.Error = err.Error()
	}
	_ = json.NewEncoder(os.Stdout).Encode(r)
	if !r.OK() {
		os.Exit(1)
	}
}
