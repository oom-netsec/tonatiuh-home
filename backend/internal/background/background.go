// Package fondo sanea la imagen de fondo de un piso (0.2): la reconoce por su contenido (PNG, JPEG o SVG), le quita los metadatos y,
// a un SVG, todo lo que pueda ejecutar o cargar algo de fuera. Lo que sale es lo único que se guarda y se sirve.
package background

import (
	"bytes"
	"encoding/xml"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"regexp"
	"strconv"
	"strings"
)

const (
	Max       = 2 << 20  // bytes: 2 MB
	maxPixels = 16 << 20 // una imagen chica que se descomprime en gigas no pasa (el núcleo tiene 192 MB)
	maxMemory = 64 << 20 // bytes ya decodificada: ancho × alto × bytes por pixel
)

// bytesPorPixel de lo que va a asignar image.Decode para ese modelo de color; lo desconocido, como el más caro.
func bytesByPixel(m color.Model) int {
	switch m {
	case color.GrayModel, color.AlphaModel:
		return 1
	case color.Gray16Model, color.Alpha16Model:
		return 2
	case color.RGBAModel, color.NRGBAModel, color.CMYKModel:
		return 4
	case color.YCbCrModel:
		return 3
	}
	if _, palette := m.(color.Palette); palette {
		return 1
	}
	return 8
}

var (
	ErrLarge      = errors.New("pasa de 2 MB")
	ErrType       = errors.New("solo PNG, JPEG o SVG")
	ErrUnreadable = errors.New("no se entiende")
)

// Imagen saneada: su tipo, sus bytes limpios y sus medidas en píxeles (nulas en un SVG sin medidas).
type Image struct {
	Type          string
	Data          []byte
	Width, Height *int
}

// Sanear lo que subió el usuario.
func Sanitize(d []byte) (Image, error) {
	if len(d) > Max {
		return Image{}, ErrLarge
	}
	switch {
	case bytes.HasPrefix(d, []byte("\x89PNG\r\n\x1a\n")):
		return reencode(d, "image/png")
	case bytes.HasPrefix(d, []byte("\xff\xd8\xff")):
		return reencode(d, "image/jpeg")
	case isSVG(d):
		return sanitizeSVG(d)
	}
	return Image{}, ErrType
}

// recodificar decodifica y vuelve a codificar: lo que no son pixeles (EXIF, XMP, comentarios, trozos de texto) no sobrevive.
func reencode(d []byte, typ string) (Image, error) {
	c, _, err := image.DecodeConfig(bytes.NewReader(d))
	if err != nil || c.Width <= 0 || c.Height <= 0 || c.Width*c.Height > maxPixels || c.Width*c.Height*bytesByPixel(c.ColorModel) > maxMemory {
		return Image{}, ErrUnreadable
	}
	img, _, err := image.Decode(bytes.NewReader(d))
	if err != nil {
		return Image{}, ErrUnreadable
	}
	var b bytes.Buffer
	if typ == "image/png" {
		err = png.Encode(&b, img)
	} else {
		err = jpeg.Encode(&b, img, &jpeg.Options{Quality: 90})
	}
	if err != nil || b.Len() > Max {
		return Image{}, ErrLarge
	}
	return Image{Type: typ, Data: b.Bytes(), Width: &c.Width, Height: &c.Height}, nil
}

func isSVG(d []byte) bool {
	t := strings.TrimLeft(string(d[:min(len(d), 512)]), "\ufeff \t\r\n")
	return strings.HasPrefix(t, "<?xml") || strings.HasPrefix(t, "<svg") || strings.HasPrefix(t, "<!--")
}

// Lo único que queda de un SVG: dibujo y texto. Sin script, style, foreignObject, image, use, a, animaciones ni enlaces de ningún tipo.
var (
	items = map[string]bool{"svg": true, "g": true, "path": true, "rect": true, "circle": true, "ellipse": true, "line": true, "polyline": true,
		"polygon": true, "text": true, "tspan": true, "title": true, "desc": true, "defs": true, "lineargradient": true, "radialgradient": true, "stop": true}
	attributes = map[string]bool{"id": true, "class": true, "d": true, "x": true, "y": true, "x1": true, "y1": true, "x2": true, "y2": true, "cx": true, "cy": true,
		"r": true, "rx": true, "ry": true, "width": true, "height": true, "points": true, "transform": true, "viewbox": true, "preserveaspectratio": true,
		"fill": true, "fill-opacity": true, "fill-rule": true, "stroke": true, "stroke-width": true, "stroke-opacity": true, "stroke-linecap": true,
		"stroke-linejoin": true, "stroke-dasharray": true, "opacity": true, "font-size": true, "font-family": true, "font-weight": true, "text-anchor": true,
		"offset": true, "stop-color": true, "stop-opacity": true, "gradientunits": true, "gradienttransform": true, "version": true}
	dangerous = regexp.MustCompile(`(?i)url\s*\(|javascript:|data:|expression\s*\(|&`)
	measure   = regexp.MustCompile(`^\s*(\d{1,6})(?:\.\d+)?\s*(?:px)?\s*$`)
)

// sanearSVG relee el XML y escribe solo lo permitido. Un DOCTYPE (entidades) o un XML que no cierra: ilegible.
func sanitizeSVG(d []byte) (Image, error) {
	if bytes.Contains(bytes.ToUpper(d), []byte("<!DOCTYPE")) || bytes.Contains(bytes.ToUpper(d), []byte("<!ENTITY")) {
		return Image{}, ErrUnreadable
	}
	x := xml.NewDecoder(bytes.NewReader(d))
	x.Strict = true
	var b bytes.Buffer
	w := xml.NewEncoder(&b)
	r := Image{Type: "image/svg+xml"}
	skip, root := 0, false // saltar: profundidad dentro de algo que se tira entero
	var stack []bool       // por elemento abierto: true si se escribió, false si se desenvolvió (su contenido se queda)
	for {
		t, err := x.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Image{}, ErrUnreadable
		}
		switch v := t.(type) {
		case xml.StartElement:
			n := strings.ToLower(v.Name.Local)
			switch {
			case skip > 0, !root && n != "svg":
				skip++
				continue
			case n == "a": // un enlace se desenvuelve: su texto se queda, el enlace no
				stack = append(stack, false)
				continue
			case !items[n]:
				skip++
				continue
			}
			e := xml.StartElement{Name: xml.Name{Local: v.Name.Local}}
			if !root {
				e.Attr = append(e.Attr, xml.Attr{Name: xml.Name{Local: "xmlns"}, Value: "http://www.w3.org/2000/svg"})
			}
			for _, a := range v.Attr {
				n := strings.ToLower(a.Name.Local)
				if a.Name.Space != "" || !attributes[n] || dangerous.MatchString(a.Value) {
					continue
				}
				if !root && (n == "width" || n == "height") {
					if m := measure.FindStringSubmatch(a.Value); m != nil {
						v, _ := strconv.Atoi(m[1])
						if n == "width" {
							r.Width = &v
						} else {
							r.Height = &v
						}
					}
				}
				e.Attr = append(e.Attr, xml.Attr{Name: xml.Name{Local: a.Name.Local}, Value: a.Value})
			}
			root = true
			stack = append(stack, true)
			if err := w.EncodeToken(e); err != nil {
				return Image{}, ErrUnreadable
			}
		case xml.EndElement:
			if skip > 0 {
				skip--
				continue
			}
			if len(stack) == 0 {
				return Image{}, ErrUnreadable
			}
			written := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if written {
				if err := w.EncodeToken(xml.EndElement{Name: xml.Name{Local: v.Name.Local}}); err != nil {
					return Image{}, ErrUnreadable
				}
			}
		case xml.CharData:
			if skip == 0 && len(stack) > 0 {
				if err := w.EncodeToken(v.Copy()); err != nil {
					return Image{}, ErrUnreadable
				}
			}
		} // comentarios, instrucciones de proceso y directivas no se copian
	}
	if !root || len(stack) != 0 {
		return Image{}, ErrUnreadable
	}
	if err := w.Flush(); err != nil {
		return Image{}, ErrUnreadable
	}
	r.Data = b.Bytes()
	return r, nil
}
