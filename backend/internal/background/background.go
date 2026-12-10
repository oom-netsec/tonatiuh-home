// Package background sanitizes a floor's background image (0.2): it recognizes it by its content (PNG, JPEG or SVG), strips its metadata
// and, from an SVG, everything that could run or load something from outside. What comes out is the only thing stored and served.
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
	maxPixels = 16 << 20 // a small image that decompresses into gigabytes does not pass (the core has 192 MB)
	maxMemory = 64 << 20 // bytes once decoded: width × height × bytes per pixel
)

// bytesByPixel is what image.Decode will allocate for that color model; an unknown one counts as the most expensive.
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
	ErrLarge      = errors.New("over 2 MB")
	ErrType       = errors.New("only PNG, JPEG or SVG")
	ErrUnreadable = errors.New("unreadable")
)

// Image is a sanitized image: its type, its clean bytes and its size in pixels (nil for an SVG without a size).
type Image struct {
	Type          string
	Data          []byte
	Width, Height *int
}

// Sanitize sanitizes what the user uploaded.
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

// reencode decodes and encodes again: whatever is not pixels (EXIF, XMP, comments, text chunks) does not survive.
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

// The only things kept from an SVG: drawing and text. No script, style, foreignObject, image, use, a, animations or links of any kind.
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

// sanitizeSVG rereads the XML and writes only what is allowed. A DOCTYPE (entities) or XML that does not close: unreadable.
func sanitizeSVG(d []byte) (Image, error) {
	if bytes.Contains(bytes.ToUpper(d), []byte("<!DOCTYPE")) || bytes.Contains(bytes.ToUpper(d), []byte("<!ENTITY")) {
		return Image{}, ErrUnreadable
	}
	x := xml.NewDecoder(bytes.NewReader(d))
	x.Strict = true
	var b bytes.Buffer
	w := xml.NewEncoder(&b)
	r := Image{Type: "image/svg+xml"}
	skip, root := 0, false // skip: depth inside something dropped whole
	var stack []bool       // per open element: true if written, false if unwrapped (its content stays)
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
			case n == "a": // a link is unwrapped: its text stays, the link does not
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
		} // comments, processing instructions and directives are not copied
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
