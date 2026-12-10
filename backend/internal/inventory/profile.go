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
	tokenKey     = "profile " // in settings, with the device's id: no new table, so going back to the previous version needs no data restored
)

// Token is what the owner writes about the hardware. None of it comes from a reading.
type Token struct {
	Serial          string     `json:"serial,omitempty"`
	OsSoftware      string     `json:"softwareOs,omitempty"`
	SoftwareVersion string     `json:"softwareVersion,omitempty"`
	Purchase        string     `json:"purchase,omitempty"` // YYYY-MM-DD
	Warranty        string     `json:"warranty,omitempty"` // the day it lasts until
	Labels          []string   `json:"labels,omitempty"`
	Documents       []Document `json:"documents,omitempty"`
	Services        []string   `json:"services,omitempty"` // the ones its agent must report as running
}

// service: a Windows, systemd or launchd service name.
var service = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._@-]{0,63}$`)

const maxServices = 32

// Document: a link or a note. Never a file.
type Document struct {
	Title string `json:"title"`
	Type  string `json:"type"` // link | note
	Value string `json:"value"`
}

// NewToken holds the fields that can be set; nil = no change, empty = remove it.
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
				return fault.Invalid(c.field, "%s: not a calendar day", c.field).T("error.profile.date", "field", c.field)
			}
		}
		*c.destination = *c.v
	}
	if f.Purchase != "" && f.Warranty != "" && f.Warranty < f.Purchase {
		return fault.Invalid("warranty", "The warranty cannot end before the purchase").T("error.profile.warranty")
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

// services: no repeats (ignoring case), up to 32.
func services(l []string) (r []string, err error) {
	for _, s := range l {
		if !service.MatchString(s) {
			return nil, fault.Invalid("watchedServices", "Service: letters, digits, space, dot, dash, underscore or @, up to 64").T("error.profile.service")
		}
		if !slices.ContainsFunc(r, func(o string) bool { return strings.EqualFold(o, s) }) {
			r = append(r, s)
		}
	}
	if len(r) > maxServices {
		return nil, fault.Invalid("watchedServices", "Up to %d services per device", maxServices).T("error.profile.services", "n", maxServices)
	}
	return r, nil
}

// labels, cleaned; of two that differ only in case, the first one stays.
func labels(l []string) (r []string, err error) {
	for _, t := range l {
		t = strings.Join(strings.FieldsFunc(t, func(c rune) bool { return c == ' ' }), " ")
		if t == "" || !utf8.ValidString(t) || utf8.RuneCountInString(t) > labelLength || strings.IndexFunc(t, unicode.IsControl) >= 0 {
			return nil, fault.Invalid("labels", "Tag: up to %d characters, no control characters", labelLength).T("error.profile.label", "n", labelLength)
		}
		if !slices.ContainsFunc(r, func(o string) bool { return SameLabel(o, t) }) {
			r = append(r, t)
		}
	}
	if len(r) > maxLabels {
		return nil, fault.Invalid("labels", "Up to %d tags per device", maxLabels).T("error.profile.labels", "n", maxLabels)
	}
	return r, nil
}

// SameLabel ignoring case.
func SameLabel(a, b string) bool { return strings.ToLower(a) == strings.ToLower(b) }

func documents(l []Document) (r []Document, err error) {
	if len(l) > maxDocuments {
		return nil, fault.Invalid("documents", "Up to %d documents per device", maxDocuments).T("error.profile.documents", "n", maxDocuments)
	}
	for _, d := range l {
		d.Title, d.Value = strings.TrimSpace(d.Title), strings.TrimSpace(d.Value)
		bad := func(t string, max int, jumps bool) bool {
			return t == "" || !utf8.ValidString(t) || utf8.RuneCountInString(t) > max || strings.IndexFunc(t, func(c rune) bool { return unicode.IsControl(c) && (c != '\n' || !jumps) }) >= 0
		}
		if bad(d.Title, titleLength, false) || bad(d.Value, valueLength, d.Type == "note") || d.Type != "note" && d.Type != "link" {
			return nil, fault.Invalid("documents", "Invalid document: a title and a link or note").T("error.profile.document")
		}
		if d.Type == "link" && !validLink(d.Value) {
			return nil, fault.Invalid("documents", "The link must be https, or http if it is on the home network, without user or password").T("error.profile.link")
		}
		r = append(r, d)
	}
	return r, nil
}

// validLink: https to anywhere; http only to the LAN: a private IP written the normal way, or a name without a dot, .local or .lan. The server never opens it.
func validLink(t string) bool {
	if strings.ContainsAny(t, " \"'<>\\`") {
		return false
	}
	u, err := url.Parse(t)
	if err != nil || u.User != nil || u.Opaque != "" || u.Hostname() == "" || strings.ContainsAny(u.Host, "%") || strings.IndexFunc(u.Host, func(r rune) bool { return r > unicode.MaxASCII }) >= 0 {
		return false // also dots from other alphabets (。) and % codes: the browser turns them into something else
	}
	h := strings.ToLower(u.Hostname())
	switch u.Scheme {
	case "https":
		return true
	case "http":
		if a, err := netip.ParseAddr(h); err == nil { // only the normal form: 134744072, 0x08080808 or 010.8.8.8 are not IPs here
			return a.IsPrivate() || a.IsLinkLocalUnicast()
		}
		return label.MatchString(strings.TrimSuffix(strings.TrimSuffix(h, ".local"), ".lan")) // a single name, without dots
	}
	return false
}

// label of a name: it starts with a letter, so it is never a number.
var label = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)

// WarrantyDays left in that time zone: 0 means today is the last day, negative means it has expired; nil without a date.
func (f Token) WarrantyDays(now time.Time, z *time.Location) *int {
	g, err := time.Parse(time.DateOnly, f.Warranty)
	if err != nil {
		return nil
	}
	a, m, d := now.In(z).Date()
	n := int(g.Sub(time.Date(a, m, d, 0, 0, 0, 0, time.UTC)).Hours() / 24)
	return &n
}

// saveToken of a device, in its same transaction.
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

// WrittenBy says who and when.
type WrittenBy struct {
	Who  string
	When time.Time
}

// Written says who set what is written by hand today in those fields (of the profile), according to the revisions there are. Missing = empty, or no longer known.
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
		for _, x := range l { // newest first: the first one where today's value appeared
			before, after := valueOf(x.Before, k), valueOf(x.After, k)
			if !reflect.DeepEqual(after, today[k]) {
				break // something changed without a revision: nobody knows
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
