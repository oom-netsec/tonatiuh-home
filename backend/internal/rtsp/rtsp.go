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
	ErrCredencial = errors.New("la cámara no aceptó el usuario o la contraseña")
	ErrSinVideo   = errors.New("contesta, pero no hay video por esa URL")
	ErrNoContesta = errors.New("la cámara no contesta")
	ErrNoEntiendo = errors.New("la cámara contestó algo que no se entiende")
	ErrSoloBasic  = errors.New("la cámara solo acepta la contraseña sin cifrar")
)

var rtpmap = regexp.MustCompile(`(?m)^a=rtpmap:\d+ ([A-Za-z0-9.-]+)/`)

const (
	maxSDP       = 64 << 10
	maxRespuesta = 128 << 10 // por respuesta, todo junto: un aparato que mande sin parar no llena la memoria
	maxRenglon   = 4 << 10
)

// Descripcion de lo que contestó: el códec del video, y si pidió Basic (usuario y contraseña sin cifrar por la LAN).
type Descripcion struct {
	Codec  string
	Basica bool
}

// Describir el video de uri (sin usuario ni contraseña: van aparte). rtsps se acepta con el certificado de la cámara, sin comprobarlo:
// es de la casa y la IP ya se comprobó.
func Describir(ctx context.Context, uri, usuario, contrasena string) (Descripcion, error) {
	var d Descripcion
	codec, err := describir(ctx, uri, usuario, contrasena, &d.Basica)
	d.Codec = codec
	return d, err
}

func describir(ctx context.Context, uri, usuario, contrasena string, basica *bool) (string, error) {
	u, err := url.Parse(uri)
	if err != nil || (u.Scheme != "rtsp" && u.Scheme != "rtsps") || u.User != nil || u.Hostname() == "" {
		return "", ErrNoEntiendo
	}
	puerto := u.Port()
	if puerto == "" {
		puerto = map[string]string{"rtsp": "554", "rtsps": "322"}[u.Scheme]
	}
	dir := net.JoinHostPort(u.Hostname(), puerto)
	d := net.Dialer{}
	var c net.Conn
	if u.Scheme == "rtsps" {
		c, err = (&tls.Dialer{NetDialer: &d, Config: &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}}).DialContext(ctx, "tcp", dir) //nolint:gosec // la cámara es de la casa
	} else {
		c, err = d.DialContext(ctx, "tcp", dir)
	}
	if err != nil {
		return "", ErrNoContesta
	}
	defer c.Close()
	if t, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(t)
	} else {
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	}
	r := bufio.NewReaderSize(io.LimitReader(c, 3*maxRespuesta), maxRenglon) // OPTIONS, DESCRIBE y quizá otro DESCRIBE
	cseq := 0
	pedir := func(metodo, auth string) (int, map[string]string, []byte, error) {
		cseq++
		q := fmt.Sprintf("%s %s RTSP/1.0\r\nCSeq: %d\r\nUser-Agent: Tonatiuh\r\n", metodo, uri, cseq)
		if metodo == "DESCRIBE" {
			q += "Accept: application/sdp\r\n"
		}
		if auth != "" {
			q += "Authorization: " + auth + "\r\n"
		}
		if _, err := io.WriteString(c, q+"\r\n"); err != nil {
			return 0, nil, nil, ErrNoContesta
		}
		return leer(r)
	}
	if _, _, _, err := pedir("OPTIONS", ""); err != nil {
		return "", err
	}
	codigo, cab, cuerpo, err := pedir("DESCRIBE", "")
	if err != nil {
		return "", err
	}
	if codigo == 401 {
		auth := autorizar(cab["www-authenticate"], "DESCRIBE", uri, usuario, contrasena)
		*basica = strings.HasPrefix(auth, "Basic ")
		if auth == "" {
			return "", ErrCredencial
		}
		if *basica { // La contraseña no viaja en claro, ni para probar; por rtsps tampoco: el certificado no se verifica y quien contesta podría no ser la cámara (audit 0.3)
			return "", ErrSoloBasic
		}
		if codigo, _, cuerpo, err = pedir("DESCRIBE", auth); err != nil {
			return "", err
		}
		if codigo == 401 {
			return "", ErrCredencial
		}
	}
	if codigo != 200 {
		return "", ErrSinVideo
	}
	video := false
	for _, renglon := range strings.Split(string(cuerpo), "\n") {
		renglon = strings.TrimSpace(renglon)
		if strings.HasPrefix(renglon, "m=") {
			video = strings.HasPrefix(renglon, "m=video")
		}
		if m := rtpmap.FindStringSubmatch(renglon); m != nil && video {
			return m[1], nil
		}
	}
	return "", ErrSinVideo
}

// renglon: uno, de a lo más maxRenglon; uno más largo no se entiende (y no se sigue leyendo).
func renglon(r *bufio.Reader) (string, error) {
	l, err := r.ReadSlice('\n')
	if errors.Is(err, bufio.ErrBufferFull) {
		return "", ErrNoEntiendo
	}
	return string(l), err
}

func leer(r *bufio.Reader) (int, map[string]string, []byte, error) {
	l, err := renglon(r)
	if errors.Is(err, ErrNoEntiendo) {
		return 0, nil, nil, err
	}
	if err != nil {
		return 0, nil, nil, ErrNoContesta
	}
	p := strings.Fields(l)
	if len(p) < 2 || !strings.HasPrefix(p[0], "RTSP/") {
		return 0, nil, nil, ErrNoEntiendo
	}
	codigo, err := strconv.Atoi(p[1])
	if err != nil {
		return 0, nil, nil, ErrNoEntiendo
	}
	cab := map[string]string{}
	for n := 0; ; n++ {
		h, err := renglon(r)
		if err != nil || n > 64 {
			return 0, nil, nil, ErrNoEntiendo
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
		return 0, nil, nil, ErrNoEntiendo
	}
	cuerpo := make([]byte, n)
	if _, err := io.ReadFull(r, cuerpo); err != nil {
		return 0, nil, nil, ErrNoEntiendo
	}
	return codigo, cab, cuerpo, nil
}

var parametro = regexp.MustCompile(`(\w+)="([^"]*)"`)

// autorizar: Digest (MD5, sin qop) o Basic, como pide la cámara; vacío si pide otra cosa.
func autorizar(pide, metodo, uri, usuario, contrasena string) string {
	switch {
	case strings.HasPrefix(strings.ToLower(pide), "digest"):
		p := map[string]string{}
		for _, m := range parametro.FindAllStringSubmatch(pide, -1) {
			p[strings.ToLower(m[1])] = m[2]
		}
		ha1 := md5.Sum([]byte(usuario + ":" + p["realm"] + ":" + contrasena))
		ha2 := md5.Sum([]byte(metodo + ":" + uri))
		r := md5.Sum([]byte(hex.EncodeToString(ha1[:]) + ":" + p["nonce"] + ":" + hex.EncodeToString(ha2[:])))
		return fmt.Sprintf(`Digest username="%s", realm="%s", nonce="%s", uri="%s", response="%s"`, usuario, p["realm"], p["nonce"], uri, hex.EncodeToString(r[:]))
	case strings.HasPrefix(strings.ToLower(pide), "basic"):
		return "Basic " + base64.StdEncoding.EncodeToString([]byte(usuario+":"+contrasena))
	}
	return ""
}
