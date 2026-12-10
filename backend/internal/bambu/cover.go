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
	rest       = 5 * time.Minute // after a failure, don't insist
	fetchLimit = 20 * time.Second
)

// coverHosts are the only hosts the image is downloaded from; the token goes to none of them.
var coverHosts = []string{"public-cdn.bblmw.com", "makerworld.bblmw.com", "or-cloud-model-prod.s3.dualstack.us-west-2.amazonaws.com", "or-cloud-model-prod.s3.us-west-2.amazonaws.com", "or-cloud-upload-prod.s3.dualstack.us-west-2.amazonaws.com"}

// Covers downloads the current job's image and keeps it in memory until the job changes.
type Covers struct {
	Module *Module
	H      *http.Client // does not follow redirects
	Log    *slog.Logger

	mu       sync.Mutex
	id       string
	png      []byte
	err      error
	until    time.Time
	rejected bool
}

// Fetch returns the preview (PNG).
func (p *Covers) Fetch(ctx context.Context) ([]byte, error) {
	id := p.Module.task()
	if id == "" {
		return nil, fault.NotFound("This print has no preview").T("error.bambu.no_cover")
	}
	p.mu.Lock() // one download at a time: the others wait for the same one
	defer p.mu.Unlock()
	now := p.Module.Now()
	if p.id == id && (p.png != nil || now.Before(p.until)) {
		return p.png, p.err
	}
	if p.rejected {
		return nil, fault.NotAvailable("bambu", "%v", ErrRejected).T("error.bambu.rejected")
	}
	c, end := context.WithTimeout(context.WithoutCancel(ctx), fetchLimit) // the viewer leaving is not the cloud failing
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
		return nil, fault.NotAvailable("bambu", "The Bambu cloud sent an unreadable reply").T("error.bambu.unreadable")
	}
	for _, h := range l.Hits {
		if h.Id.String() != id || h.Serial != p.Module.Account.Serial || h.Cover == "" {
			continue
		}
		u, err := url.Parse(h.Cover)
		if err != nil || u.Scheme != "https" || u.User != nil || !slices.Contains(coverHosts, u.Host) {
			if err == nil {
				p.Log.Warn("preview on a host not in the list", "host", u.Hostname()) // without the path: it is signed
			}
			return nil, fault.NotAvailable("bambu", "The preview is hosted on a server that isn't allowed").T("error.bambu.server")
		}
		if d, err = p.read(ctx, h.Cover, maxCover, false); err != nil {
			return nil, err
		}
		c, err := png.DecodeConfig(bytes.NewReader(d))
		if err != nil || c.Width > maxSide || c.Height > maxSide {
			return nil, fault.NotAvailable("bambu", "The preview isn't a valid PNG").T("error.bambu.not_png")
		}
		return d, nil
	}
	return nil, fault.NotFound("The Bambu cloud has no preview for that job").T("error.bambu.no_cloud_cover")
}

// read never returns the original error: it carries the signed address.
func (p *Covers) read(ctx context.Context, dir string, limit int64, withToken bool) ([]byte, error) {
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, dir, nil)
	if err != nil {
		return nil, fault.NotAvailable("bambu", "Invalid preview address").T("error.bambu.address")
	}
	q.Header.Set("User-Agent", "tonatiuh")
	if withToken {
		q.Header.Set("Authorization", "Bearer "+p.Module.Account.Token.Value())
	}
	r, err := p.H.Do(q)
	if err != nil {
		return nil, fault.NotAvailable("bambu", "The Bambu cloud isn't responding").T("error.bambu.not_answering")
	}
	defer r.Body.Close()
	if withToken && r.StatusCode == http.StatusUnauthorized {
		p.rejected = true
		return nil, fault.NotAvailable("bambu", "%v", ErrRejected).T("error.bambu.rejected")
	}
	if r.StatusCode != http.StatusOK {
		return nil, fault.NotAvailable("bambu", "The Bambu cloud replied %d", r.StatusCode).T("error.bambu.replied", "code", r.StatusCode)
	}
	d, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err == nil && int64(len(d)) > limit {
		err = errors.New("too large")
	}
	if err != nil {
		return nil, fault.NotAvailable("bambu", "The Bambu cloud's reply was cut off or is too large").T("error.bambu.cut_off")
	}
	return d, nil
}
