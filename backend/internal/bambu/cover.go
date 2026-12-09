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

	"tonatiuh/backend/internal/fault"
)

const (
	api        = "https://api.bambulab.com/v1/user-service/my/tasks?limit=20"
	maxList    = 1 << 20
	maxCover   = 2 << 20
	maxSide    = 4096
	rest       = 5 * time.Minute // tras fallar no se insiste
	fetchLimit = 20 * time.Second
)

// hostsPortada son los únicos de donde se baja la imagen; el token no va a ninguno.
var coverHosts = []string{"public-cdn.bblmw.com", "makerworld.bblmw.com", "or-cloud-model-prod.s3.dualstack.us-west-2.amazonaws.com", "or-cloud-model-prod.s3.us-west-2.amazonaws.com", "or-cloud-upload-prod.s3.dualstack.us-west-2.amazonaws.com"}

// Portadas baja la imagen de la tarea en curso y la guarda en memoria hasta que cambie.
type Covers struct {
	Module *Module
	H      *http.Client // sin seguir redirecciones
	Log    *slog.Logger

	mu       sync.Mutex
	id       string
	png      []byte
	err      error
	until    time.Time
	rejected bool
}

// Traer la portada (PNG).
func (p *Covers) Fetch(ctx context.Context) ([]byte, error) {
	id := p.Module.task()
	if id == "" {
		return nil, fault.NotFound("Lo que imprime no tiene portada").T("error.bambu.sin_portada")
	}
	p.mu.Lock() // una descarga a la vez: los demás esperan la misma
	defer p.mu.Unlock()
	now := p.Module.Now()
	if p.id == id && (p.png != nil || now.Before(p.until)) {
		return p.png, p.err
	}
	if p.rejected {
		return nil, fault.NotAvailable("bambu", "%v", ErrRejected).T("error.bambu.rechazada")
	}
	c, end := context.WithTimeout(context.WithoutCancel(ctx), fetchLimit) // que quien mira se vaya no es que la nube falle
	defer end()
	p.id, p.until = id, now.Add(rest)
	p.png, p.err = p.lower(c, id)
	return p.png, p.err
}

func (p *Covers) lower(ctx context.Context, id string) ([]byte, error) {
	d, err := p.read(ctx, api, maxList, true)
	if err != nil {
		return nil, err
	}
	var l struct {
		Hits []struct {
			Id     json.Number `json:"id"`
			Serial string      `json:"deviceId"`
			Cover  string      `json:"cover"`
		} `json:"hits"`
	}
	if json.Unmarshal(d, &l) != nil {
		return nil, fault.NotAvailable("bambu", "La nube de Bambu contestó algo ilegible").T("error.bambu.ilegible")
	}
	for _, h := range l.Hits {
		if h.Id.String() != id || h.Serial != p.Module.Account.Serial || h.Cover == "" {
			continue
		}
		u, err := url.Parse(h.Cover)
		if err != nil || u.Scheme != "https" || u.User != nil || !slices.Contains(coverHosts, u.Host) {
			if err == nil {
				p.Log.Warn("portada en un host que no está en la lista", "host", u.Hostname()) // sin la ruta: va firmada
			}
			return nil, fault.NotAvailable("bambu", "La portada está en un servidor no permitido").T("error.bambu.servidor")
		}
		if d, err = p.read(ctx, h.Cover, maxCover, false); err != nil {
			return nil, err
		}
		c, err := png.DecodeConfig(bytes.NewReader(d))
		if err != nil || c.Width > maxSide || c.Height > maxSide {
			return nil, fault.NotAvailable("bambu", "La portada no es una imagen PNG válida").T("error.bambu.no_png")
		}
		return d, nil
	}
	return nil, fault.NotFound("La nube de Bambu no tiene portada de esa tarea").T("error.bambu.sin_portada_nube")
}

// leer nunca devuelve el error original: lleva la dirección firmada.
func (p *Covers) read(ctx context.Context, dir string, limit int64, withToken bool) ([]byte, error) {
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, dir, nil)
	if err != nil {
		return nil, fault.NotAvailable("bambu", "Dirección de portada inválida").T("error.bambu.direccion")
	}
	q.Header.Set("User-Agent", "tonatiuh")
	if withToken {
		q.Header.Set("Authorization", "Bearer "+p.Module.Account.Token.Value())
	}
	r, err := p.H.Do(q)
	if err != nil {
		return nil, fault.NotAvailable("bambu", "La nube de Bambu no contesta").T("error.bambu.no_contesta")
	}
	defer r.Body.Close()
	if withToken && r.StatusCode == http.StatusUnauthorized {
		p.rejected = true
		return nil, fault.NotAvailable("bambu", "%v", ErrRejected).T("error.bambu.rechazada")
	}
	if r.StatusCode != http.StatusOK {
		return nil, fault.NotAvailable("bambu", "La nube de Bambu respondió %d", r.StatusCode).T("error.bambu.respondio", "codigo", r.StatusCode)
	}
	d, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err == nil && int64(len(d)) > limit {
		err = errors.New("demasiado grande")
	}
	if err != nil {
		return nil, fault.NotAvailable("bambu", "La respuesta de la nube de Bambu se cortó o es demasiado grande").T("error.bambu.cortada")
	}
	return d, nil
}
