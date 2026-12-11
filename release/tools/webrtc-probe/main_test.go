package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pion/ice/v4"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

// loopback: both peers only on lo, no mDNS: the test needs no network at all.
func loopback() *webrtc.API {
	var s webrtc.SettingEngine
	s.SetIncludeLoopbackCandidate(true)
	s.SetInterfaceFilter(func(n string) bool { return n == "lo" })
	s.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)
	s.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
	return webrtc.NewAPI(webrtc.WithSettingEngine(s))
}

// camera plays go2rtc's side of /api/ws: an answer, then trickled candidates, and a synthetic H.264 RTP stream (if send).
// With fail set, it answers the offer with go2rtc's {"type":"error"} instead.
func camera(t *testing.T, send bool, fail string) *httptest.Server {
	up := websocket.Upgrader{}
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("__Host-tonatiuh"); err != nil || c.Value != "session" || r.URL.Query().Get("key") != "k1" {
			http.Error(w, "no", http.StatusUnauthorized) // the edge's forward_auth
			return
		}
		ws, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		var mu sync.Mutex
		write := func(m message) { mu.Lock(); defer mu.Unlock(); _ = ws.WriteJSON(m) }
		var m message
		if err := ws.ReadJSON(&m); err != nil || m.Type != "webrtc/offer" {
			t.Errorf("first message: %+v %v", m, err)
			return
		}
		if fail != "" {
			write(message{Type: "error", Value: fail})
			return
		}
		pc, err := loopback().NewPeerConnection(webrtc.Configuration{})
		if err != nil {
			t.Error(err)
			return
		}
		defer pc.Close()
		track, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264, ClockRate: 90000}, "video", "test")
		if err != nil {
			t.Error(err)
			return
		}
		if _, err := pc.AddTrack(track); err != nil {
			t.Error(err)
			return
		}
		answered := make(chan struct{})
		pc.OnICECandidate(func(c *webrtc.ICECandidate) {
			if c != nil {
				<-answered // like go2rtc: candidates only after the answer
				write(message{Type: "webrtc/candidate", Value: c.ToJSON().Candidate})
			}
		})
		if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: m.Value}); err != nil {
			t.Error(err)
			return
		}
		a, err := pc.CreateAnswer(nil)
		if err == nil {
			err = pc.SetLocalDescription(a)
		}
		if err != nil {
			t.Error(err)
			return
		}
		write(message{Type: "webrtc/answer", Value: a.SDP})
		close(answered)
		done := make(chan struct{})
		go func() { // the probe's candidates, as the web app sends them
			defer close(done)
			for {
				var c message
				if ws.ReadJSON(&c) != nil {
					return
				}
				if c.Type == "webrtc/candidate" {
					mid := "0"
					_ = pc.AddICECandidate(webrtc.ICECandidateInit{Candidate: c.Value, SDPMid: &mid})
				}
			}
		}()
		for seq := uint16(0); send; seq++ {
			select {
			case <-done:
				return
			case <-time.After(20 * time.Millisecond):
			}
			_ = track.WriteRTP(&rtp.Packet{Header: rtp.Header{Version: 2, SequenceNumber: seq, Timestamp: uint32(seq) * 1800}, Payload: []byte{0x65, 0x88, 0x84, 0x00}})
		}
		<-done
	}))
	t.Cleanup(s.Close)
	return s
}

func pin(s *httptest.Server) string {
	sum := sha256.Sum256(s.Certificate().Raw)
	return strings.ToUpper(hex.EncodeToString(sum[:])) // upper case, as openssl prints it
}

func options(s *httptest.Server) Options {
	return Options{
		URL:         "wss://tonatiuh.local/video/ws?src=cam&key=k1",
		Connect:     strings.TrimPrefix(s.URL, "https://"),
		Fingerprint: pin(s),
		Cookie:      "__Host-tonatiuh=session",
		Timeout:     15 * time.Second,
		Count:       time.Second,
		API:         loopback(),
	}
}

func TestVideoArrives(t *testing.T) {
	r, err := Probe(context.Background(), options(camera(t, true, "")))
	if err != nil || r.ICE != "connected" || !r.DTLS || r.RTP == 0 || r.Codec != "video/H264" || !r.OK() {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestNoPacketsIsNotOK(t *testing.T) {
	r, err := Probe(context.Background(), options(camera(t, false, "")))
	if err != nil || r.ICE != "connected" || !r.DTLS || r.RTP != 0 || r.OK() {
		t.Fatalf("connected without video must not pass: %+v %v", r, err)
	}
}

func TestWrongFingerprint(t *testing.T) {
	o := options(camera(t, true, ""))
	o.Fingerprint = strings.Repeat("ab", 32)
	if r, err := Probe(context.Background(), o); err == nil || r.OK() || !strings.Contains(err.Error(), "fingerprint") {
		t.Fatalf("another certificate must be refused: %+v %v", r, err)
	}
}

func TestBadFingerprintFlag(t *testing.T) {
	o := options(camera(t, true, ""))
	for _, f := range []string{"", "xyz", strings.Repeat("a", 63)} {
		o.Fingerprint = f
		if _, err := Probe(context.Background(), o); err == nil {
			t.Fatalf("fingerprint %q accepted", f)
		}
	}
}

func TestWithoutCookie(t *testing.T) {
	o := options(camera(t, true, ""))
	o.Cookie = ""
	if r, err := Probe(context.Background(), o); err == nil || r.OK() {
		t.Fatalf("the edge refused it, the probe must fail: %+v %v", r, err)
	}
}

func TestServerError(t *testing.T) {
	r, err := Probe(context.Background(), options(camera(t, true, "streams: wrong user or password")))
	if err == nil || r.OK() || !strings.Contains(err.Error(), "wrong user or password") {
		t.Fatalf("go2rtc's error must come out: %+v %v", r, err)
	}
}

func TestTimeout(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err == nil {
			defer ws.Close()
			_, _, _ = ws.ReadMessage()
			time.Sleep(3 * time.Second) // never answers
		}
	}))
	defer s.Close()
	o := options(s)
	o.Cookie, o.Timeout = "", time.Second
	start := time.Now()
	if r, err := Probe(context.Background(), o); err == nil || r.OK() || time.Since(start) > 2500*time.Millisecond {
		t.Fatalf("must give up at the timeout: %+v %v after %v", r, err, time.Since(start))
	}
}
