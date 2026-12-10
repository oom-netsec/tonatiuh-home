// Package firma autentica las peticiones entre servicios: HMAC de método, ruta, hora, número único y cuerpo, por socket Unix.
package signing

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/fault"
)

const (
	header    = "X-Tonatiuh-Signature"
	window    = 30 * time.Second
	maxBody   = 4 << 20
	minKey    = 32
	maxUnique = 10_000
)

// Llave compartida entre dos servicios.
type Key []byte

// LeerLlave la lee de un archivo que solo su dueño puede leer.
func ReadKey(rpath string) (Key, error) {
	i, err := os.Stat(rpath)
	if err != nil {
		return nil, err
	}
	if i.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%s: debe tener permisos 600", rpath)
	}
	d, err := os.ReadFile(rpath)
	if err != nil {
		return nil, err
	}
	if d = bytes.TrimSpace(d); len(d) < minKey {
		return nil, fmt.Errorf("%s: la llave debe tener %d caracteres o más", rpath, minKey)
	}
	return d, nil
}

func (l Key) sum(method, rpath, t, unique string, body []byte) string {
	h := sha256.Sum256(body)
	m := hmac.New(sha256.New, l)
	fmt.Fprintf(m, "%s\n%s\n%s\n%s\n%x", method, rpath, t, unique, h)
	return hex.EncodeToString(m.Sum(nil))
}

// Cliente habla con un servicio por su socket.
type Client struct {
	key Key
	h   *http.Client
}

// NuevoCliente no conecta hasta la primera petición.
func NewClient(socket string, l Key) *Client {
	t := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", socket)
	}, MaxIdleConns: 4, IdleConnTimeout: time.Minute}
	return &Client{key: l, h: &http.Client{Transport: t}}
}

// ErrSinServicio: no hubo con quién hablar, la petición no salió. ErrSinRespuesta: salió y no se sabe qué pasó.
var (
	ErrNoService  = errors.New("el servicio no contesta")
	ErrNoResponse = errors.New("el servicio no terminó de contestar")
)

// Pedir manda datos (JSON, o nada) y deja la respuesta en destino (JSON, *[]byte o nada). Un error del otro lado llega como *fallo.Fallo.
func (c *Client) Request(ctx context.Context, method, rpath string, data, destination any) error {
	var body []byte
	if data != nil {
		var err error
		if body, err = json.Marshal(data); err != nil {
			return err
		}
	}
	p, err := http.NewRequestWithContext(ctx, method, "http://internal"+rpath, bytes.NewReader(body))
	if err != nil {
		return err
	}
	u := make([]byte, 16)
	_, _ = rand.Read(u)
	t, unique := strconv.FormatInt(time.Now().Unix(), 10), hex.EncodeToString(u)
	p.Header.Set(header, t+" "+unique+" "+c.key.sum(method, p.URL.RequestURI(), t, unique, body))
	r, err := c.h.Do(p)
	var network *net.OpError
	if errors.As(err, &network) && network.Op == "dial" {
		return fmt.Errorf("%w: %w", ErrNoService, err)
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNoResponse, err)
	}
	defer r.Body.Close()
	d, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNoResponse, err)
	}
	if len(d) > maxBody {
		return errors.New("respuesta demasiado grande")
	}
	if r.StatusCode >= 400 {
		f := &fault.Failed{}
		if json.Unmarshal(d, f) != nil || f.Code == "" {
			return fmt.Errorf("respuesta %d", r.StatusCode)
		}
		f.HTTP = r.StatusCode
		return f
	}
	switch x := destination.(type) {
	case nil:
		return nil
	case *[]byte:
		*x = d
		return nil
	}
	return json.Unmarshal(d, destination)
}

// Exigir deja pasar solo peticiones firmadas, recientes y no repetidas.
func Require(l Key, now func() time.Time, continues http.Handler) http.Handler {
	var mu sync.Mutex
	unique := map[string]time.Time{}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
		parts := strings.Fields(r.Header.Get(header))
		if err != nil || len(parts) != 3 || !hmac.Equal([]byte(parts[2]), []byte(l.sum(r.Method, r.URL.RequestURI(), parts[0], parts[1], body))) {
			Respond(w, fault.NoSession("signature", "Petición sin firma válida"))
			return
		}
		t, err := strconv.ParseInt(parts[0], 10, 64)
		a := now()
		if d := a.Sub(time.Unix(t, 0)); err != nil || d > window || d < -window {
			Respond(w, fault.NoSession("signature_old", "Petición fuera de tiempo: revisa el reloj"))
			return
		}
		mu.Lock()
		_, repeated := unique[parts[1]]
		full := false
		if !repeated {
			if len(unique) >= maxUnique {
				for k, v := range unique {
					if a.Sub(v) > 2*window {
						delete(unique, k)
					}
				}
				full = len(unique) >= maxUnique
			}
			if !full {
				unique[parts[1]] = a
			}
		}
		mu.Unlock()
		if repeated || full {
			Respond(w, fault.NoSession("signature_replayed", "Petición repetida"))
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		continues.ServeHTTP(w, r)
	})
}

// Responder manda datos en JSON, o un error con su formato.
func Respond(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	if err, es := data.(error); es {
		f := fault.From(err)
		if f == nil {
			f = (&fault.Failed{HTTP: 500, Code: "internal", Message: "Error interno"}).T("error.request.internal")
		}
		w.WriteHeader(f.HTTP)
		data = f
	}
	if data != nil {
		_ = json.NewEncoder(w).Encode(data)
	}
}

// Leer el cuerpo JSON de una petición, sin campos de más.
func Read(r *http.Request, destination any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(destination); err != nil {
		return fault.Invalid("json", "Petición inválida")
	}
	return nil
}

// Escuchar abre el socket (0660) quitando uno viejo que nadie atiende.
func Listen(rpath string) (net.Listener, error) {
	if c, err := net.Dial("unix", rpath); err == nil {
		_ = c.Close()
		return nil, fmt.Errorf("%s: ya hay un servicio escuchando", rpath)
	}
	if err := os.Remove(rpath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	l, err := net.Listen("unix", rpath)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(rpath, 0o660); err != nil {
		return nil, errors.Join(err, l.Close())
	}
	return l, nil
}
