// Package firma autentica las peticiones entre servicios: HMAC de método, ruta, hora, número único y cuerpo, por socket Unix.
package firma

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

	"tonatiuh/backend/internal/fallo"
)

const (
	cabecera  = "X-Tonatiuh-Firma"
	ventana   = 30 * time.Second
	maxCuerpo = 4 << 20
	minLlave  = 32
	maxUnicos = 10_000
)

// Llave compartida entre dos servicios.
type Llave []byte

// LeerLlave la lee de un archivo que solo su dueño puede leer.
func LeerLlave(ruta string) (Llave, error) {
	i, err := os.Stat(ruta)
	if err != nil {
		return nil, err
	}
	if i.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%s: debe tener permisos 600", ruta)
	}
	d, err := os.ReadFile(ruta)
	if err != nil {
		return nil, err
	}
	if d = bytes.TrimSpace(d); len(d) < minLlave {
		return nil, fmt.Errorf("%s: la llave debe tener %d caracteres o más", ruta, minLlave)
	}
	return d, nil
}

func (l Llave) suma(metodo, ruta, t, unico string, cuerpo []byte) string {
	h := sha256.Sum256(cuerpo)
	m := hmac.New(sha256.New, l)
	fmt.Fprintf(m, "%s\n%s\n%s\n%s\n%x", metodo, ruta, t, unico, h)
	return hex.EncodeToString(m.Sum(nil))
}

// Cliente habla con un servicio por su socket.
type Cliente struct {
	llave Llave
	h     *http.Client
}

// NuevoCliente no conecta hasta la primera petición.
func NuevoCliente(socket string, l Llave) *Cliente {
	t := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", socket)
	}, MaxIdleConns: 4, IdleConnTimeout: time.Minute}
	return &Cliente{llave: l, h: &http.Client{Transport: t}}
}

// ErrSinServicio: no hubo con quién hablar, la petición no salió. ErrSinRespuesta: salió y no se sabe qué pasó.
var (
	ErrSinServicio  = errors.New("el servicio no contesta")
	ErrSinRespuesta = errors.New("el servicio no terminó de contestar")
)

// Pedir manda datos (JSON, o nada) y deja la respuesta en destino (JSON, *[]byte o nada). Un error del otro lado llega como *fallo.Fallo.
func (c *Cliente) Pedir(ctx context.Context, metodo, ruta string, datos, destino any) error {
	var cuerpo []byte
	if datos != nil {
		var err error
		if cuerpo, err = json.Marshal(datos); err != nil {
			return err
		}
	}
	p, err := http.NewRequestWithContext(ctx, metodo, "http://interno"+ruta, bytes.NewReader(cuerpo))
	if err != nil {
		return err
	}
	u := make([]byte, 16)
	_, _ = rand.Read(u)
	t, unico := strconv.FormatInt(time.Now().Unix(), 10), hex.EncodeToString(u)
	p.Header.Set(cabecera, t+" "+unico+" "+c.llave.suma(metodo, p.URL.RequestURI(), t, unico, cuerpo))
	r, err := c.h.Do(p)
	var red *net.OpError
	if errors.As(err, &red) && red.Op == "dial" {
		return fmt.Errorf("%w: %w", ErrSinServicio, err)
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrSinRespuesta, err)
	}
	defer r.Body.Close()
	d, err := io.ReadAll(io.LimitReader(r.Body, maxCuerpo+1))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrSinRespuesta, err)
	}
	if len(d) > maxCuerpo {
		return errors.New("respuesta demasiado grande")
	}
	if r.StatusCode >= 400 {
		f := &fallo.Fallo{}
		if json.Unmarshal(d, f) != nil || f.Codigo == "" {
			return fmt.Errorf("respuesta %d", r.StatusCode)
		}
		f.HTTP = r.StatusCode
		return f
	}
	switch x := destino.(type) {
	case nil:
		return nil
	case *[]byte:
		*x = d
		return nil
	}
	return json.Unmarshal(d, destino)
}

// Exigir deja pasar solo peticiones firmadas, recientes y no repetidas.
func Exigir(l Llave, ahora func() time.Time, sigue http.Handler) http.Handler {
	var mu sync.Mutex
	unicos := map[string]time.Time{}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cuerpo, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCuerpo))
		partes := strings.Fields(r.Header.Get(cabecera))
		if err != nil || len(partes) != 3 || !hmac.Equal([]byte(partes[2]), []byte(l.suma(r.Method, r.URL.RequestURI(), partes[0], partes[1], cuerpo))) {
			Responder(w, fallo.SinSesion("firma", "Petición sin firma válida"))
			return
		}
		t, err := strconv.ParseInt(partes[0], 10, 64)
		a := ahora()
		if d := a.Sub(time.Unix(t, 0)); err != nil || d > ventana || d < -ventana {
			Responder(w, fallo.SinSesion("firma_vieja", "Petición fuera de tiempo: revisa el reloj"))
			return
		}
		mu.Lock()
		_, repetido := unicos[partes[1]]
		lleno := false
		if !repetido {
			if len(unicos) >= maxUnicos {
				for k, v := range unicos {
					if a.Sub(v) > 2*ventana {
						delete(unicos, k)
					}
				}
				lleno = len(unicos) >= maxUnicos
			}
			if !lleno {
				unicos[partes[1]] = a
			}
		}
		mu.Unlock()
		if repetido || lleno {
			Responder(w, fallo.SinSesion("firma_repetida", "Petición repetida"))
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(cuerpo))
		sigue.ServeHTTP(w, r)
	})
}

// Responder manda datos en JSON, o un error con su formato.
func Responder(w http.ResponseWriter, datos any) {
	w.Header().Set("Content-Type", "application/json")
	if err, es := datos.(error); es {
		f := fallo.De(err)
		if f == nil {
			f = (&fallo.Fallo{HTTP: 500, Codigo: "interno", Mensaje: "Error interno"}).T("error.peticion.interno")
		}
		w.WriteHeader(f.HTTP)
		datos = f
	}
	if datos != nil {
		_ = json.NewEncoder(w).Encode(datos)
	}
}

// Leer el cuerpo JSON de una petición, sin campos de más.
func Leer(r *http.Request, destino any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(destino); err != nil {
		return fallo.Invalido("json", "Petición inválida")
	}
	return nil
}

// Escuchar abre el socket (0660) quitando uno viejo que nadie atiende.
func Escuchar(ruta string) (net.Listener, error) {
	if c, err := net.Dial("unix", ruta); err == nil {
		_ = c.Close()
		return nil, fmt.Errorf("%s: ya hay un servicio escuchando", ruta)
	}
	if err := os.Remove(ruta); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	l, err := net.Listen("unix", ruta)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(ruta, 0o660); err != nil {
		return nil, errors.Join(err, l.Close())
	}
	return l, nil
}
