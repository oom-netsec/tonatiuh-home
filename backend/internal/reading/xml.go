package reading

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// XMLDecoder for a device's SOAP answer: besides UTF-8, the single-byte prologs some routers declare (ISO-8859-1, Latin-1,
// Windows-1252 read as Latin-1, US-ASCII) instead of failing the whole reading (audit 0.4, C19).
func XMLDecoder(b []byte) *xml.Decoder {
	d := xml.NewDecoder(bytes.NewReader(b))
	d.CharsetReader = func(label string, in io.Reader) (io.Reader, error) {
		switch strings.ToLower(label) {
		case "iso-8859-1", "iso8859-1", "latin1", "latin-1", "windows-1252", "cp1252", "us-ascii", "ascii":
			raw, err := io.ReadAll(io.LimitReader(in, 16<<20))
			if err != nil {
				return nil, err
			}
			out := make([]byte, 0, len(raw)+len(raw)/4)
			for _, c := range raw {
				out = utf8.AppendRune(out, rune(c))
			}
			return bytes.NewReader(out), nil
		}
		return nil, fmt.Errorf("the device's XML is in %s", label)
	}
	return d
}
