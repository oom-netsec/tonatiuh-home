package rtsp

import (
	"bufio"
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var ctx = context.Background()

// servidorFalso: contesta OPTIONS y DESCRIBE con digest; anota los métodos que le piden.
func servidorFalso(t *testing.T, usuario, clave string) (string, func() []string) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	var mu sync.Mutex
	var metodos []string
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
					linea, err := r.ReadString('\n')
					if err != nil {
						return
					}
					partes := strings.Fields(linea)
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
					metodos = append(metodos, partes[0])
					mu.Unlock()
					cseq := cab["cseq"]
					if partes[0] == "OPTIONS" {
						fmt.Fprintf(c, "RTSP/1.0 200 OK\r\nCSeq: %s\r\nPublic: OPTIONS, DESCRIBE, SETUP, PLAY\r\n\r\n", cseq)
						continue
					}
					ha1 := md5.Sum([]byte(usuario + ":camara:" + clave))
					ha2 := md5.Sum([]byte("DESCRIBE:" + partes[1]))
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
	return l.Addr().String(), func() []string { mu.Lock(); defer mu.Unlock(); return append([]string{}, metodos...) }
}

func TestDescribir(t *testing.T) {
	dir, metodos := servidorFalso(t, "u", "secreto-camara-prueba")
	d, err := Describir(ctx, "rtsp://"+dir+"/stream1", "u", "secreto-camara-prueba")
	if err != nil || d.Codec != "H264" || d.Basica {
		t.Fatal(d, err)
	}
	for _, m := range metodos() {
		if m != "OPTIONS" && m != "DESCRIBE" {
			t.Error("pidió", m)
		}
	}
	_, err = Describir(ctx, "rtsp://"+dir+"/stream1", "u", "otra")
	if err != ErrCredencial || strings.Contains(err.Error(), "otra") || strings.Contains(err.Error(), dir) {
		t.Fatal(err)
	}
}

// Un aparato que manda sin parar y sin salto de renglón no se lee entero: hay tope por respuesta (revisión de 1.13).
func TestRespuestaSinFin(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var mandado atomic.Int64
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		basura := bytes.Repeat([]byte("x"), 64<<10)
		for range 300 * 16 { // hasta 300 MB
			n, err := c.Write(basura)
			mandado.Add(int64(n))
			if err != nil {
				return
			}
		}
	}()
	ini := time.Now()
	if _, err := Describir(ctx, "rtsp://"+l.Addr().String()+"/x", "u", "c"); err != ErrNoEntiendo {
		t.Fatal(err)
	}
	if mandado.Load() > 8<<20 || time.Since(ini) > 5*time.Second { // el socket aguanta algo en vuelo; nada cerca de lo que mandaría
		t.Errorf("leyó de más: %d bytes en %v", mandado.Load(), time.Since(ini))
	}
}

// Si la cámara pide Basic por rtsp sin cifrar, no se le manda (1.16): se dice, y el usuario y la contraseña no viajan en claro.
func TestPideBasic(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	mandada := make(chan string, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		r := bufio.NewReader(c)
		for {
			linea, err := r.ReadString('\n')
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
			case strings.HasPrefix(linea, "OPTIONS"):
				fmt.Fprint(c, "RTSP/1.0 200 OK\r\nCSeq: 1\r\n\r\n")
			case strings.Contains(cab, "Basic "):
				mandada <- cab
				sdp := "m=video 0 RTP/AVP 96\r\na=rtpmap:96 H265/90000\r\n"
				fmt.Fprintf(c, "RTSP/1.0 200 OK\r\nCSeq: 3\r\nContent-Length: %d\r\n\r\n%s", len(sdp), sdp)
			default:
				fmt.Fprint(c, "RTSP/1.0 401 Unauthorized\r\nCSeq: 2\r\nWWW-Authenticate: Basic realm=\"x\"\r\n\r\n")
			}
		}
	}()
	d, err := Describir(ctx, "rtsp://"+l.Addr().String()+"/x", "u", "c")
	if !errors.Is(err, ErrSoloBasic) || !d.Basica {
		t.Fatal(d, err)
	}
	select {
	case c := <-mandada:
		t.Fatal("mandó Basic en claro:", c)
	default:
	}
}
