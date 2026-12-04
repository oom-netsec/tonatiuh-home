package inventario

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

	"tonatiuh/backend/internal/fallo"
)

const (
	maxEtiquetas  = 12
	largoEtiqueta = 24
	maxDocumentos = 10
	largoTitulo   = 60
	largoValor    = 1000
	claveFicha    = "ficha " // en ajustes, con el id del equipo: sin tabla nueva, volver a la versión anterior no exige reponer datos
)

// Ficha es lo que el dueño escribe del aparato. Nada de esto sale de una lectura.
type Ficha struct {
	Serie           string      `json:"serie,omitempty"`
	SoftwareSO      string      `json:"softwareSO,omitempty"`
	SoftwareVersion string      `json:"softwareVersion,omitempty"`
	Compra          string      `json:"compra,omitempty"`   // AAAA-MM-DD
	Garantia        string      `json:"garantia,omitempty"` // hasta qué día
	Etiquetas       []string    `json:"etiquetas,omitempty"`
	Documentos      []Documento `json:"documentos,omitempty"`
	Servicios       []string    `json:"servicios,omitempty"` // los que su agente debe decir que corren (1.14)
}

// servicio: un nombre de servicio de Windows, systemd o launchd.
var servicio = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._@-]{0,63}$`)

const maxServicios = 32

// Documento: un enlace o una nota. Nunca un archivo.
type Documento struct {
	Titulo string `json:"titulo"`
	Tipo   string `json:"tipo"` // enlace | nota
	Valor  string `json:"valor"`
}

// FichaNueva son los campos que se pueden poner; nulo = sin cambio, vacío = quitarlo.
type FichaNueva struct {
	Serie, SoftwareSO, SoftwareVersion, Compra, Garantia *string
	Etiquetas                                            *[]string
	Documentos                                           *[]Documento
	Servicios                                            *[]string
}

func (f Ficha) copia() Ficha {
	f.Etiquetas, f.Documentos, f.Servicios = slices.Clone(f.Etiquetas), slices.Clone(f.Documentos), slices.Clone(f.Servicios)
	return f
}

func (n FichaNueva) aplicar(f *Ficha) (err error) {
	for _, c := range []struct {
		v       *string
		campo   string
		destino *string
	}{{n.Serie, "serie", &f.Serie}, {n.SoftwareSO, "softwareSO", &f.SoftwareSO}, {n.SoftwareVersion, "softwareVersion", &f.SoftwareVersion}} {
		if c.v != nil {
			if *c.destino, err = texto(c.campo, *c.v, 64, false); err != nil {
				return err
			}
		}
	}
	for _, c := range []struct {
		v       *string
		campo   string
		destino *string
	}{{n.Compra, "compra", &f.Compra}, {n.Garantia, "garantia", &f.Garantia}} {
		if c.v == nil {
			continue
		}
		if *c.v != "" {
			if _, err := time.Parse(time.DateOnly, *c.v); err != nil {
				return fallo.Invalido(c.campo, "%s: no es un día del calendario", c.campo).T("error.ficha.fecha", "campo", c.campo)
			}
		}
		*c.destino = *c.v
	}
	if f.Compra != "" && f.Garantia != "" && f.Garantia < f.Compra {
		return fallo.Invalido("garantia", "La garantía no puede acabar antes de la compra").T("error.ficha.garantia")
	}
	if n.Etiquetas != nil {
		if f.Etiquetas, err = etiquetas(*n.Etiquetas); err != nil {
			return err
		}
	}
	if n.Documentos != nil {
		if f.Documentos, err = documentos(*n.Documentos); err != nil {
			return err
		}
	}
	if n.Servicios != nil {
		f.Servicios, err = servicios(*n.Servicios)
	}
	return err
}

// servicios: sin repetir (sin mirar mayúsculas), hasta 32.
func servicios(l []string) (r []string, err error) {
	for _, s := range l {
		if !servicio.MatchString(s) {
			return nil, fallo.Invalido("serviciosVigilados", "Servicio: letras, cifras, espacio, punto, guion, guion bajo o @, hasta 64").T("error.ficha.servicio")
		}
		if !slices.ContainsFunc(r, func(o string) bool { return strings.EqualFold(o, s) }) {
			r = append(r, s)
		}
	}
	if len(r) > maxServicios {
		return nil, fallo.Invalido("serviciosVigilados", "Hasta %d servicios por equipo", maxServicios).T("error.ficha.servicios", "n", maxServicios)
	}
	return r, nil
}

// etiquetas limpias; de dos que solo cambian en mayúsculas queda la primera.
func etiquetas(l []string) (r []string, err error) {
	for _, t := range l {
		t = strings.Join(strings.FieldsFunc(t, func(c rune) bool { return c == ' ' }), " ")
		if t == "" || !utf8.ValidString(t) || utf8.RuneCountInString(t) > largoEtiqueta || strings.IndexFunc(t, unicode.IsControl) >= 0 {
			return nil, fallo.Invalido("etiquetas", "Etiqueta: hasta %d caracteres, sin caracteres de control", largoEtiqueta).T("error.ficha.etiqueta", "n", largoEtiqueta)
		}
		if !slices.ContainsFunc(r, func(o string) bool { return MismaEtiqueta(o, t) }) {
			r = append(r, t)
		}
	}
	if len(r) > maxEtiquetas {
		return nil, fallo.Invalido("etiquetas", "Hasta %d etiquetas por equipo", maxEtiquetas).T("error.ficha.etiquetas", "n", maxEtiquetas)
	}
	return r, nil
}

// MismaEtiqueta sin mirar mayúsculas.
func MismaEtiqueta(a, b string) bool { return strings.ToLower(a) == strings.ToLower(b) }

func documentos(l []Documento) (r []Documento, err error) {
	if len(l) > maxDocumentos {
		return nil, fallo.Invalido("documentos", "Hasta %d documentos por equipo", maxDocumentos).T("error.ficha.documentos", "n", maxDocumentos)
	}
	for _, d := range l {
		d.Titulo, d.Valor = strings.TrimSpace(d.Titulo), strings.TrimSpace(d.Valor)
		malo := func(t string, max int, saltos bool) bool {
			return t == "" || !utf8.ValidString(t) || utf8.RuneCountInString(t) > max || strings.IndexFunc(t, func(c rune) bool { return unicode.IsControl(c) && (c != '\n' || !saltos) }) >= 0
		}
		if malo(d.Titulo, largoTitulo, false) || malo(d.Valor, largoValor, d.Tipo == "nota") || d.Tipo != "nota" && d.Tipo != "enlace" {
			return nil, fallo.Invalido("documentos", "Documento inválido: título y enlace o nota").T("error.ficha.documento")
		}
		if d.Tipo == "enlace" && !enlaceValido(d.Valor) {
			return nil, fallo.Invalido("documentos", "El enlace es https, o http si es de la red de la casa, sin usuario ni contraseña").T("error.ficha.enlace")
		}
		r = append(r, d)
	}
	return r, nil
}

// enlaceValido: https a donde sea; http solo a la LAN: una IP privada escrita normal, o un nombre sin punto, .local o .lan. El servidor nunca lo abre.
func enlaceValido(t string) bool {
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
		return etiqueta.MatchString(strings.TrimSuffix(strings.TrimSuffix(h, ".local"), ".lan")) // un solo nombre, sin puntos
	}
	return false
}

// etiqueta de un nombre: empieza con letra, así nunca es un número.
var etiqueta = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)

// DiasDeGarantia que faltan en esa zona: 0 hoy es el último, negativo ya venció; nulo sin fecha.
func (f Ficha) DiasDeGarantia(ahora time.Time, z *time.Location) *int {
	g, err := time.Parse(time.DateOnly, f.Garantia)
	if err != nil {
		return nil
	}
	a, m, d := ahora.In(z).Date()
	n := int(g.Sub(time.Date(a, m, d, 0, 0, 0, 0, time.UTC)).Hours() / 24)
	return &n
}

// guardarFicha de un equipo, en su misma transacción.
func (c *cambio) guardarFicha(id string, f Ficha) error {
	if reflect.ValueOf(f).IsZero() {
		return c.exec("DELETE FROM ajustes WHERE clave = ?", claveFicha+id)
	}
	j, err := json.Marshal(f)
	if err != nil {
		return err
	}
	return c.exec("INSERT OR REPLACE INTO ajustes VALUES (?,?)", claveFicha+id, string(j))
}

// EscritoPor quién y cuándo.
type EscritoPor struct {
	Quien  string
	Cuando time.Time
}

// Escrito dice quién puso lo que hoy está a mano en esos campos (de la ficha), según las revisiones que hay. Falta = vacío, o ya no se sabe.
func (v *Inventario) Escrito(ctx context.Context, e *Equipo, campos ...string) (map[string]EscritoPor, error) {
	hoy, r := map[string]any{}, map[string]EscritoPor{}
	j, err := json.Marshal(e)
	if err == nil {
		err = json.Unmarshal(j, &hoy)
	}
	if err != nil {
		return nil, err
	}
	l, err := v.Revisiones(ctx, "equipo", e.ID, 0, 500)
	if err != nil {
		return nil, err
	}
	for _, k := range campos {
		if hoy[k] == nil {
			continue
		}
		for _, x := range l { // de la más nueva: la primera en que apareció el valor de hoy
			antes, despues := valorDe(x.Antes, k), valorDe(x.Despues, k)
			if !reflect.DeepEqual(despues, hoy[k]) {
				break // algo cambió sin revisión: no se sabe
			}
			if !reflect.DeepEqual(antes, despues) {
				r[k] = EscritoPor{x.Quien, x.Cuando}
				break
			}
		}
	}
	return r, nil
}

func valorDe(j *string, campo string) any {
	if j == nil {
		return nil
	}
	m := map[string]any{}
	if json.Unmarshal([]byte(*j), &m) != nil {
		return nil
	}
	return m[campo]
}
