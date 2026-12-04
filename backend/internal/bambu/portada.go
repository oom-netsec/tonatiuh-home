package bambu

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"

	"tonatiuh/backend/internal/fallo"
)

const (
	api        = "https://api.bambulab.com/v1/user-service/my/tasks?limit=20"
	maxLista   = 1 << 20
	maxPortada = 2 << 20
	maxLado    = 4096
	reposo     = 5 * time.Minute // tras fallar no se insiste
	topeTraer  = 20 * time.Second
)

// hostsPortada son los únicos de donde se baja la imagen; el token no va a ninguno.
var hostsPortada = []string{"public-cdn.bblmw.com", "makerworld.bblmw.com", "or-cloud-model-prod.s3.dualstack.us-west-2.amazonaws.com", "or-cloud-model-prod.s3.us-west-2.amazonaws.com", "or-cloud-upload-prod.s3.dualstack.us-west-2.amazonaws.com"}

// Portadas baja la imagen de la tarea en curso y la guarda en memoria hasta que cambie.
type Portadas struct {
	Modulo *Modulo
	H      *http.Client // sin seguir redirecciones
	Log    *slog.Logger

	mu        sync.Mutex
	id        string
	png       []byte
	err       error
	hasta     time.Time
	rechazada bool
}

// Traer la portada (PNG).
func (p *Portadas) Traer(ctx context.Context) ([]byte, error) {
	id := p.Modulo.tarea()
	if id == "" {
		return nil, fallo.NoExiste("Lo que imprime no tiene portada").T("error.bambu.sin_portada")
	}
	p.mu.Lock() // una descarga a la vez: los demás esperan la misma
	defer p.mu.Unlock()
	ahora := p.Modulo.Ahora()
	if p.id == id && (p.png != nil || ahora.Before(p.hasta)) {
		return p.png, p.err
	}
	if p.rechazada {
		return nil, fallo.NoDisponible("bambu", "%v", ErrRechazada).T("error.bambu.rechazada")
	}
	c, fin := context.WithTimeout(context.WithoutCancel(ctx), topeTraer) // que quien mira se vaya no es que la nube falle
	defer fin()
	p.id, p.hasta = id, ahora.Add(reposo)
	p.png, p.err = p.bajar(c, id)
	return p.png, p.err
}

func (p *Portadas) bajar(ctx context.Context, id string) ([]byte, error) {
	d, err := p.leer(ctx, api, maxLista, true)
	if err != nil {
		return nil, err
	}
	var l struct {
		Hits []struct {
			ID    json.Number `json:"id"`
			Serie string      `json:"deviceId"`
			Cover string      `json:"cover"`
		} `json:"hits"`
	}
	if json.Unmarshal(d, &l) != nil {
		return nil, fallo.NoDisponible("bambu", "La nube de Bambu contestó algo ilegible").T("error.bambu.ilegible")
	}
	for _, h := range l.Hits {
		if h.ID.String() != id || h.Serie != p.Modulo.Cuenta.Serie || h.Cover == "" {
			continue
		}
		u, err := url.Parse(h.Cover)
		if err != nil || u.Scheme != "https" || u.User != nil || !slices.Contains(hostsPortada, u.Host) {
			if err == nil {
				p.Log.Warn("portada en un host que no está en la lista", "host", u.Hostname()) // sin la ruta: va firmada
			}
			return nil, fallo.NoDisponible("bambu", "La portada está en un servidor no permitido").T("error.bambu.servidor")
		}
		if d, err = p.leer(ctx, h.Cover, maxPortada, false); err != nil {
			return nil, err
		}
		c, err := png.DecodeConfig(bytes.NewReader(d))
		if err != nil || c.Width > maxLado || c.Height > maxLado {
			return nil, fallo.NoDisponible("bambu", "La portada no es una imagen PNG válida").T("error.bambu.no_png")
		}
		return d, nil
	}
	return nil, fallo.NoExiste("La nube de Bambu no tiene portada de esa tarea").T("error.bambu.sin_portada_nube")
}

// leer nunca devuelve el error original: lleva la dirección firmada.
func (p *Portadas) leer(ctx context.Context, dir string, tope int64, conToken bool) ([]byte, error) {
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, dir, nil)
	if err != nil {
		return nil, fallo.NoDisponible("bambu", "Dirección de portada inválida").T("error.bambu.direccion")
	}
	q.Header.Set("User-Agent", "tonatiuh")
	if conToken {
		q.Header.Set("Authorization", "Bearer "+p.Modulo.Cuenta.Token.Valor())
	}
	r, err := p.H.Do(q)
	if err != nil {
		return nil, fallo.NoDisponible("bambu", "La nube de Bambu no contesta").T("error.bambu.no_contesta")
	}
	defer r.Body.Close()
	if conToken && r.StatusCode == http.StatusUnauthorized {
		p.rechazada = true
		return nil, fallo.NoDisponible("bambu", "%v", ErrRechazada).T("error.bambu.rechazada")
	}
	if r.StatusCode != http.StatusOK {
		return nil, fallo.NoDisponible("bambu", "La nube de Bambu respondió %d", r.StatusCode).T("error.bambu.respondio", "codigo", r.StatusCode)
	}
	d, err := io.ReadAll(io.LimitReader(r.Body, tope+1))
	if err == nil && int64(len(d)) > tope {
		err = errors.New("demasiado grande")
	}
	if err != nil {
		return nil, fallo.NoDisponible("bambu", "La respuesta de la nube de Bambu se cortó o es demasiado grande").T("error.bambu.cortada")
	}
	return d, nil
}
