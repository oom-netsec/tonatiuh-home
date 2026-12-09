package rtsp

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/md5"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var ctx = context.Background()

// servidorFalso: contesta OPTIONS y DESCRIBE con digest; anota los métodos que le piden.
func fakeServer(t *testing.T, user, keyName string) (string, func() []string) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	var mu sync.Mutex
	var methods []string
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				r := bufio.NewReader(c)
				for {
					timeline, err := r.ReadString('\n')
					if err != nil {
						return
					}
					parts := strings.Fields(timeline)
					cab := map[string]string{}
					for {
						h, _ := r.ReadString('\n')
						if strings.TrimSpace(h) == "" {
							break
						}
						k, v, _ := strings.Cut(h, ":")
						cab[strings.ToLower(k)] = strings.TrimSpace(v)
					}
					mu.Lock()
					methods = append(methods, parts[0])
					mu.Unlock()
					cseq := cab["cseq"]
					if parts[0] == "OPTIONS" {
						fmt.Fprintf(c, "RTSP/1.0 200 OK\r\nCSeq: %s\r\nPublic: OPTIONS, DESCRIBE, SETUP, PLAY\r\n\r\n", cseq)
						continue
					}
					ha1 := md5.Sum([]byte(user + ":camara:" + keyName))
					ha2 := md5.Sum([]byte("DESCRIBE:" + parts[1]))
					resp := md5.Sum([]byte(hex.EncodeToString(ha1[:]) + ":abc:" + hex.EncodeToString(ha2[:])))
					if !strings.Contains(cab["authorization"], `response="`+hex.EncodeToString(resp[:])+`"`) {
						fmt.Fprintf(c, "RTSP/1.0 401 Unauthorized\r\nCSeq: %s\r\nWWW-Authenticate: Digest realm=\"camara\", nonce=\"abc\"\r\n\r\n", cseq)
						continue
					}
					sdp := "v=0\r\nm=video 0 RTP/AVP 96\r\na=rtpmap:96 H264/90000\r\nm=audio 0 RTP/AVP 8\r\na=rtpmap:8 PCMA/8000\r\n"
					fmt.Fprintf(c, "RTSP/1.0 200 OK\r\nCSeq: %s\r\nContent-Type: application/sdp\r\nContent-Length: %d\r\n\r\n%s", cseq, len(sdp), sdp)
				}
			}()
		}
	}()
	return l.Addr().String(), func() []string { mu.Lock(); defer mu.Unlock(); return append([]string{}, methods...) }
}

func TestDescribe(t *testing.T) {
	dir, methods := fakeServer(t, "u", "secreto-camara-prueba")
	d, err := Describe(ctx, "rtsp://"+dir+"/stream1", "u", "secreto-camara-prueba")
	if err != nil || d.Codec != "H264" || d.Basic {
		t.Fatal(d, err)
	}
	for _, m := range methods() {
		if m != "OPTIONS" && m != "DESCRIBE" {
			t.Error("pidió", m)
		}
	}
	_, err = Describe(ctx, "rtsp://"+dir+"/stream1", "u", "otra")
	if err != ErrCredential || strings.Contains(err.Error(), "otra") || strings.Contains(err.Error(), dir) {
		t.Fatal(err)
	}
}

// Un aparato que manda sin parar y sin salto de renglón no se lee entero: hay tope por respuesta.
func TestResponseWithoutEnd(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var sent atomic.Int64
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		garbage := bytes.Repeat([]byte("x"), 64<<10)
		for range 300 * 16 { // hasta 300 MB
			n, err := c.Write(garbage)
			sent.Add(int64(n))
			if err != nil {
				return
			}
		}
	}()
	ini := time.Now()
	if _, err := Describe(ctx, "rtsp://"+l.Addr().String()+"/x", "u", "c"); err != ErrNotUnderstood {
		t.Fatal(err)
	}
	if sent.Load() > 8<<20 || time.Since(ini) > 5*time.Second { // el socket aguanta algo en vuelo; nada cerca de lo que mandaría
		t.Errorf("leyó de más: %d bytes en %v", sent.Load(), time.Since(ini))
	}
}

// Si la cámara pide Basic por rtsp sin cifrar, no se le manda: se dice, y el usuario y la contraseña no viajan en claro.
func TestAsksBasic(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	sent := make(chan string, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		r := bufio.NewReader(c)
		for {
			timeline, err := r.ReadString('\n')
			if err != nil {
				return
			}
			cab := ""
			for {
				h, _ := r.ReadString('\n')
				if strings.TrimSpace(h) == "" {
					break
				}
				cab += h
			}
			switch {
			case strings.HasPrefix(timeline, "OPTIONS"):
				fmt.Fprint(c, "RTSP/1.0 200 OK\r\nCSeq: 1\r\n\r\n")
			case strings.Contains(cab, "Basic "):
				sent <- cab
				sdp := "m=video 0 RTP/AVP 96\r\na=rtpmap:96 H265/90000\r\n"
				fmt.Fprintf(c, "RTSP/1.0 200 OK\r\nCSeq: 3\r\nContent-Length: %d\r\n\r\n%s", len(sdp), sdp)
			default:
				fmt.Fprint(c, "RTSP/1.0 401 Unauthorized\r\nCSeq: 2\r\nWWW-Authenticate: Basic realm=\"x\"\r\n\r\n")
			}
		}
	}()
	d, err := Describe(ctx, "rtsp://"+l.Addr().String()+"/x", "u", "c")
	if !errors.Is(err, ErrBasicOnly) || !d.Basic {
		t.Fatal(d, err)
	}
	select {
	case c := <-sent:
		t.Fatal("mandó Basic en claro:", c)
	default:
	}
}

// Audit 0.3: over rtsps the certificate is not verified (a camera's is self-signed), so whoever answers could be impersonating it:
// Basic is not sent there either, only Digest.
func TestAsksBasicByRtsps(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	right, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{right}, PrivateKey: key}}})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	sent := make(chan string, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		r := bufio.NewReader(c)
		for {
			cab := ""
			for {
				h, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if strings.TrimSpace(h) == "" {
					break
				}
				cab += h
			}
			switch {
			case strings.HasPrefix(cab, "OPTIONS"):
				fmt.Fprint(c, "RTSP/1.0 200 OK\r\nCSeq: 1\r\n\r\n")
			case strings.Contains(cab, "Basic "):
				sent <- cab
				fmt.Fprint(c, "RTSP/1.0 200 OK\r\nCSeq: 3\r\nContent-Length: 0\r\n\r\n")
			default:
				fmt.Fprint(c, "RTSP/1.0 401 Unauthorized\r\nCSeq: 2\r\nWWW-Authenticate: Basic realm=\"x\"\r\n\r\n")
			}
		}
	}()
	d, err := Describe(ctx, "rtsps://"+l.Addr().String()+"/x", "u", "c")
	if !errors.Is(err, ErrBasicOnly) || !d.Basic {
		t.Fatal(d, err)
	}
	select {
	case c := <-sent:
		t.Fatal("sent Basic to an unverified peer:", c)
	default:
	}
}
