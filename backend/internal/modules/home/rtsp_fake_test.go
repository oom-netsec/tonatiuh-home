package home

import (
	"bufio"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
)

// fakeRtsp answers OPTIONS and DESCRIBE with digest; it records the methods asked of it.
func fakeRtsp(t *testing.T, user, keyName string) (string, func() []string) {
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
