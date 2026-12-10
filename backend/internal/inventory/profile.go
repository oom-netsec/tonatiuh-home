package inventory

import (
	"context"
	"encoding/json"
	"net/netip"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"tonatiuh/backend/internal/fault"
)

const (
	maxLabels    = 12
	labelLength  = 24
	maxDocuments = 10
	titleLength  = 60
	valueLength  = 1000
	tokenKey     = "profile " // en ajustes, con el id del equipo: sin tabla nueva, volver a la versión anterior no exige reponer datos
)

// Ficha es lo que el dueño escribe del aparato. Nada de esto sale de una lectura.
type Token struct {
	Serial          string     `json:"serial,omitempty"`
	OsSoftware      string     `json:"softwareOs,omitempty"`
	SoftwareVersion string     `json:"softwareVersion,omitempty"`
	Purchase        string     `json:"purchase,omitempty"` // AAAA-MM-DD
	Warranty        string     `json:"warranty,omitempty"` // hasta qué día
	Labels          []string   `json:"labels,omitempty"`
	Documents       []Document `json:"documents,omitempty"`
	Services        []string   `json:"services,omitempty"` // los que su agente debe decir que corren
}

// servicio: un nombre de servicio de Windows, systemd o launchd.
var service = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._@-]{0,63}$`)

const maxServices = 32

// Documento: un enlace o una nota. Nunca un archivo.
type Document struct {
	Title string `json:"title"`
	Type  string `json:"type"` // enlace | nota
	Value string `json:"value"`
}

// FichaNueva son los campos que se pueden poner; nulo = sin cambio, vacío = quitarlo.
type NewToken struct {
	Serial, OsSoftware, SoftwareVersion, Purchase, Warranty *string
	Labels                                                  *[]string
	Documents                                               *[]Document
	Services                                                *[]string
}

func (f Token) archive() Token {
	f.Labels, f.Documents, f.Services = slices.Clone(f.Labels), slices.Clone(f.Documents), slices.Clone(f.Services)
	return f
}

func (n NewToken) apply(f *Token) (err error) {
	for _, c := range []struct {
		v           *string
		field       string
		destination *string
	}{{v: n.Serial, field: "serial", destination: &f.Serial}, {v: n.OsSoftware, field: "softwareOs", destination: &f.OsSoftware}, {v: n.SoftwareVersion, field: "softwareVersion", destination: &f.SoftwareVersion}} {
		if c.v != nil {
			if *c.destination, err = text(c.field, *c.v, 64, false); err != nil {
				return err
			}
		}
	}
	for _, c := range []struct {
		v           *string
		field       string
		destination *string
	}{{v: n.Purchase, field: "purchase", destination: &f.Purchase}, {v: n.Warranty, field: "warranty", destination: &f.Warranty}} {
		if c.v == nil {
			continue
		}
		if *c.v != "" {
			if _, err := time.Parse(time.DateOnly, *c.v); err != nil {
				return fault.Invalid(c.field, "%s: no es un día del calendario", c.field).T("error.profile.date", "field", c.field)
			}
		}
		*c.destination = *c.v
	}
	if f.Purchase != "" && f.Warranty != "" && f.Warranty < f.Purchase {
		return fault.Invalid("warranty", "La garantía no puede acabar antes de la compra").T("error.profile.warranty")
	}
	if n.Labels != nil {
		if f.Labels, err = labels(*n.Labels); err != nil {
			return err
		}
	}
	if n.Documents != nil {
		if f.Documents, err = documents(*n.Documents); err != nil {
			return err
		}
	}
	if n.Services != nil {
		f.Services, err = services(*n.Services)
	}
	return err
}

// servicios: sin repetir (sin mirar mayúsculas), hasta 32.
func services(l []string) (r []string, err error) {
	for _, s := range l {
		if !service.MatchString(s) {
			return nil, fault.Invalid("watchedServices", "Servicio: letras, cifras, espacio, punto, guion, guion bajo o @, hasta 64").T("error.profile.service")
		}
		if !slices.ContainsFunc(r, func(o string) bool { return strings.EqualFold(o, s) }) {
			r = append(r, s)
		}
	}
	if len(r) > maxServices {
		return nil, fault.Invalid("watchedServices", "Hasta %d servicios por equipo", maxServices).T("error.profile.services", "n", maxServices)
	}
	return r, nil
}

// etiquetas limpias; de dos que solo cambian en mayúsculas queda la primera.
func labels(l []string) (r []string, err error) {
	for _, t := range l {
		t = strings.Join(strings.FieldsFunc(t, func(c rune) bool { return c == ' ' }), " ")
		if t == "" || !utf8.ValidString(t) || utf8.RuneCountInString(t) > labelLength || strings.IndexFunc(t, unicode.IsControl) >= 0 {
			return nil, fault.Invalid("labels", "Etiqueta: hasta %d caracteres, sin caracteres de control", labelLength).T("error.profile.label", "n", labelLength)
		}
		if !slices.ContainsFunc(r, func(o string) bool { return SameLabel(o, t) }) {
			r = append(r, t)
		}
	}
	if len(r) > maxLabels {
		return nil, fault.Invalid("labels", "Hasta %d etiquetas por equipo", maxLabels).T("error.profile.labels", "n", maxLabels)
	}
	return r, nil
}

// MismaEtiqueta sin mirar mayúsculas.
func SameLabel(a, b string) bool { return strings.ToLower(a) == strings.ToLower(b) }

func documents(l []Document) (r []Document, err error) {
	if len(l) > maxDocuments {
		return nil, fault.Invalid("documents", "Hasta %d documentos por equipo", maxDocuments).T("error.profile.documents", "n", maxDocuments)
	}
	for _, d := range l {
		d.Title, d.Value = strings.TrimSpace(d.Title), strings.TrimSpace(d.Value)
		bad := func(t string, max int, jumps bool) bool {
			return t == "" || !utf8.ValidString(t) || utf8.RuneCountInString(t) > max || strings.IndexFunc(t, func(c rune) bool { return unicode.IsControl(c) && (c != '\n' || !jumps) }) >= 0
		}
		if bad(d.Title, titleLength, false) || bad(d.Value, valueLength, d.Type == "note") || d.Type != "note" && d.Type != "link" {
			return nil, fault.Invalid("documents", "Documento inválido: título y enlace o nota").T("error.profile.document")
		}
		if d.Type == "link" && !validLink(d.Value) {
			return nil, fault.Invalid("documents", "El enlace es https, o http si es de la red de la casa, sin usuario ni contraseña").T("error.profile.link")
		}
		r = append(r, d)
	}
	return r, nil
}

// enlaceValido: https a donde sea; http solo a la LAN: una IP privada escrita normal, o un nombre sin punto, .local o .lan. El servidor nunca lo abre.
func validLink(t string) bool {
	if strings.ContainsAny(t, " \"'<>\\`") {
		return false
	}
	u, err := url.Parse(t)
	if err != nil || u.User != nil || u.Opaque != "" || u.Hostname() == "" || strings.ContainsAny(u.Host, "%") || strings.IndexFunc(u.Host, func(r rune) bool { return r > unicode.MaxASCII }) >= 0 {
		return false // también puntos de otros alfabetos (。) y códigos %: el navegador los vuelve otra cosa
	}
	h := strings.ToLower(u.Hostname())
	switch u.Scheme {
	case "https":
		return true
	case "http":
		if a, err := netip.ParseAddr(h); err == nil { // solo la forma normal: 134744072, 0x08080808 o 010.8.8.8 no son IP aquí
			return a.IsPrivate() || a.IsLinkLocalUnicast()
		}
		return label.MatchString(strings.TrimSuffix(strings.TrimSuffix(h, ".local"), ".lan")) // un solo nombre, sin puntos
	}
	return false
}

// etiqueta de un nombre: empieza con letra, así nunca es un número.
var label = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)

// DiasDeGarantia que faltan en esa zona: 0 hoy es el último, negativo ya venció; nulo sin fecha.
func (f Token) WarrantyDays(now time.Time, z *time.Location) *int {
	g, err := time.Parse(time.DateOnly, f.Warranty)
	if err != nil {
		return nil
	}
	a, m, d := now.In(z).Date()
	n := int(g.Sub(time.Date(a, m, d, 0, 0, 0, 0, time.UTC)).Hours() / 24)
	return &n
}

// guardarFicha de un equipo, en su misma transacción.
func (c *change) saveToken(id string, f Token) error {
	if reflect.ValueOf(f).IsZero() {
		return c.exec("DELETE FROM settings WHERE key = ?", tokenKey+id)
	}
	j, err := json.Marshal(f)
	if err != nil {
		return err
	}
	return c.exec("INSERT OR REPLACE INTO settings VALUES (?,?)", tokenKey+id, string(j))
}

// EscritoPor quién y cuándo.
type WrittenBy struct {
	Who  string
	When time.Time
}

// Escrito dice quién puso lo que hoy está a mano en esos campos (de la ficha), según las revisiones que hay. Falta = vacío, o ya no se sabe.
func (v *Inventory) Written(ctx context.Context, e *Device, fields ...string) (map[string]WrittenBy, error) {
	today, r := map[string]any{}, map[string]WrittenBy{}
	j, err := json.Marshal(e)
	if err == nil {
		err = json.Unmarshal(j, &today)
	}
	if err != nil {
		return nil, err
	}
	l, err := v.Revisions(ctx, "device", e.ID, 0, 500)
	if err != nil {
		return nil, err
	}
	for _, k := range fields {
		if today[k] == nil {
			continue
		}
		for _, x := range l { // de la más nueva: la primera en que apareció el valor de hoy
			before, after := valueOf(x.Before, k), valueOf(x.After, k)
			if !reflect.DeepEqual(after, today[k]) {
				break // algo cambió sin revisión: no se sabe
			}
			if !reflect.DeepEqual(before, after) {
				r[k] = WrittenBy{x.Who, x.When}
				break
			}
		}
	}
	return r, nil
}

func valueOf(j *string, field string) any {
	if j == nil {
		return nil
	}
	m := map[string]any{}
	if json.Unmarshal([]byte(*j), &m) != nil {
		return nil
	}
	return m[field]
}
