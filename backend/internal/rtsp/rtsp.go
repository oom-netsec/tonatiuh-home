// Package rtsp prueba que una URL de video conteste: solo OPTIONS y DESCRIBE (contrato/camaras.yaml), nunca SETUP, PLAY, RECORD ni
// ANNOUNCE. Nada de lo que regresa lleva la URL ni la contraseña.
package rtsp

import (
	"bufio"
	"context"
	"crypto/md5"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Errores que se distinguen.
var (
	ErrCredential    = errors.New("la cámara no aceptó el usuario o la contraseña")
	ErrNoVideo       = errors.New("contesta, pero no hay video por esa URL")
	ErrNotAnswers    = errors.New("la cámara no contesta")
	ErrNotUnderstood = errors.New("la cámara contestó algo que no se entiende")
	ErrBasicOnly     = errors.New("la cámara solo acepta la contraseña sin cifrar")
)

var rtpmap = regexp.MustCompile(`(?m)^a=rtpmap:\d+ ([A-Za-z0-9.-]+)/`)

const (
	maxSDP      = 64 << 10
	maxResponse = 128 << 10 // por respuesta, todo junto: un aparato que mande sin parar no llena la memoria
	maxLine     = 4 << 10
)

// Descripcion de lo que contestó: el códec del video, y si pidió Basic (usuario y contraseña sin cifrar por la LAN).
type Description struct {
	Codec string
	Basic bool
}

// Describir el video de uri (sin usuario ni contraseña: van aparte). rtsps se acepta con el certificado de la cámara, sin comprobarlo:
// es de la casa y la IP ya se comprobó.
func Describe(ctx context.Context, uri, user, password string) (Description, error) {
	var d Description
	codec, err := describe(ctx, uri, user, password, &d.Basic)
	d.Codec = codec
	return d, err
}

func describe(ctx context.Context, uri, user, password string, basic *bool) (string, error) {
	u, err := url.Parse(uri)
	if err != nil || (u.Scheme != "rtsp" && u.Scheme != "rtsps") || u.User != nil || u.Hostname() == "" {
		return "", ErrNotUnderstood
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"rtsp": "554", "rtsps": "322"}[u.Scheme]
	}
	dir := net.JoinHostPort(u.Hostname(), port)
	d := net.Dialer{}
	var c net.Conn
	if u.Scheme == "rtsps" {
		c, err = (&tls.Dialer{NetDialer: &d, Config: &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}}).DialContext(ctx, "tcp", dir) //nolint:gosec // la cámara es de la casa
	} else {
		c, err = d.DialContext(ctx, "tcp", dir)
	}
	if err != nil {
		return "", ErrNotAnswers
	}
	defer c.Close()
	if t, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(t)
	} else {
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	}
	r := bufio.NewReaderSize(io.LimitReader(c, 3*maxResponse), maxLine) // OPTIONS, DESCRIBE y quizá otro DESCRIBE
	cseq := 0
	ask := func(method, auth string) (int, map[string]string, []byte, error) {
		cseq++
		q := fmt.Sprintf("%s %s RTSP/1.0\r\nCSeq: %d\r\nUser-Agent: Tonatiuh\r\n", method, uri, cseq)
		if method == "DESCRIBE" {
			q += "Accept: application/sdp\r\n"
		}
		if auth != "" {
			q += "Authorization: " + auth + "\r\n"
		}
		if _, err := io.WriteString(c, q+"\r\n"); err != nil {
			return 0, nil, nil, ErrNotAnswers
		}
		return read(r)
	}
	if _, _, _, err := ask("OPTIONS", ""); err != nil {
		return "", err
	}
	code, cab, body, err := ask("DESCRIBE", "")
	if err != nil {
		return "", err
	}
	if code == 401 {
		auth := authorize(cab["www-authenticate"], "DESCRIBE", uri, user, password)
		*basic = strings.HasPrefix(auth, "Basic ")
		if auth == "" {
			return "", ErrCredential
		}
		if *basic { // La contraseña no viaja en claro, ni para probar; por rtsps tampoco: el certificado no se verifica y quien contesta podría no ser la cámara (audit 0.3)
			return "", ErrBasicOnly
		}
		if code, _, body, err = ask("DESCRIBE", auth); err != nil {
			return "", err
		}
		if code == 401 {
			return "", ErrCredential
		}
	}
	if code != 200 {
		return "", ErrNoVideo
	}
	video := false
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "m=") {
			video = strings.HasPrefix(line, "m=video")
		}
		if m := rtpmap.FindStringSubmatch(line); m != nil && video {
			return m[1], nil
		}
	}
	return "", ErrNoVideo
}

// renglon: uno, de a lo más maxRenglon; uno más largo no se entiende (y no se sigue leyendo).
func line(r *bufio.Reader) (string, error) {
	l, err := r.ReadSlice('\n')
	if errors.Is(err, bufio.ErrBufferFull) {
		return "", ErrNotUnderstood
	}
	return string(l), err
}

func read(r *bufio.Reader) (int, map[string]string, []byte, error) {
	l, err := line(r)
	if errors.Is(err, ErrNotUnderstood) {
		return 0, nil, nil, err
	}
	if err != nil {
		return 0, nil, nil, ErrNotAnswers
	}
	p := strings.Fields(l)
	if len(p) < 2 || !strings.HasPrefix(p[0], "RTSP/") {
		return 0, nil, nil, ErrNotUnderstood
	}
	code, err := strconv.Atoi(p[1])
	if err != nil {
		return 0, nil, nil, ErrNotUnderstood
	}
	cab := map[string]string{}
	for n := 0; ; n++ {
		h, err := line(r)
		if err != nil || n > 64 {
			return 0, nil, nil, ErrNotUnderstood
		}
		if strings.TrimSpace(h) == "" {
			break
		}
		k, v, _ := strings.Cut(h, ":")
		if k = strings.ToLower(strings.TrimSpace(k)); cab[k] == "" { // la primera: Digest suele ir antes que Basic
			cab[k] = strings.TrimSpace(v)
		}
	}
	n, _ := strconv.Atoi(cab["content-length"])
	if n < 0 || n > maxSDP {
		return 0, nil, nil, ErrNotUnderstood
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		return 0, nil, nil, ErrNotUnderstood
	}
	return code, cab, body, nil
}

var parameter = regexp.MustCompile(`(\w+)="([^"]*)"`)

// autorizar: Digest (MD5, sin qop) o Basic, como pide la cámara; vacío si pide otra cosa.
func authorize(asks, method, uri, user, password string) string {
	switch {
	case strings.HasPrefix(strings.ToLower(asks), "digest"):
		p := map[string]string{}
		for _, m := range parameter.FindAllStringSubmatch(asks, -1) {
			p[strings.ToLower(m[1])] = m[2]
		}
		ha1 := md5.Sum([]byte(user + ":" + p["realm"] + ":" + password))
		ha2 := md5.Sum([]byte(method + ":" + uri))
		r := md5.Sum([]byte(hex.EncodeToString(ha1[:]) + ":" + p["nonce"] + ":" + hex.EncodeToString(ha2[:])))
		return fmt.Sprintf(`Digest username="%s", realm="%s", nonce="%s", uri="%s", response="%s"`, user, p["realm"], p["nonce"], uri, hex.EncodeToString(r[:]))
	case strings.HasPrefix(strings.ToLower(asks), "basic"):
		return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+password))
	}
	return ""
}
