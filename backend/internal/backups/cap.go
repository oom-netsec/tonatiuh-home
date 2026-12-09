// Package respaldos guarda las configuraciones de los equipos y las compara enteras. Traen contraseñas: en pantalla salen tapadas.
package backups

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
)

var (
	// líneas que cambian solas en la config del switch: no cuentan como cambio
	noise = regexp.MustCompile(`(?m)^(! (Last configuration change|NVRAM config last updated)|Current configuration|Using \d+ out of|Building configuration|ntp clock-period).*\n?`)
	// la running trae el certificado entero y la startup no
	certificate = regexp.MustCompile(`(?m)^( certificate self-signed \S+)[^\n]*\n(?:  [0-9A-F ]+\n)*(?:\s+quit\n)?`)
	iosSecret   = regexp.MustCompile(`(?im)\b(secret|password|passwd|community-map|community|key-string|psk|passphrase|key|auth(?:entication)? (?:md5|sha)|priv(?:acy)? (?:des|3des|aes)(?: \d+)?)\b((?:[ \t](?:\d|ascii|hex))*[ \t]+\S.*)$`)
	// HSRP, VRRP y NHRP: la contraseña va justo después de «authentication»
	authentication = regexp.MustCompile(`(?im)^(\s*(?:standby(?: \d+)?|vrrp \d+|ip nhrp) authentication(?: text)?)[ \t]+(\S.*)$`)
	hostSNMP       = regexp.MustCompile(`(?im)^(\s*snmp-server host \S+)[ ]+(\S.*)$`) // la comunidad va suelta al final
	inURL          = regexp.MustCompile(`://[^\s/@:]+:[^\s/@]+@`)
	jsonSecret     = regexp.MustCompile(`(?i)secret|passw|passphrase|psk|community|(^|[-:])keys?($|-string|-material)|credential|token`)
)

// tapador marca cada secreto con una huella corta que solo sirve para ver si cambió: la sal es nueva en cada arranque.
type capper struct{ out []byte }

func newCapper() capper {
	s := make([]byte, 32)
	_, _ = rand.Read(s)
	return capper{s}
}

func (t capper) brand(v string) string {
	h := hmac.New(sha256.New, t.out)
	h.Write([]byte(v))
	return "‹oculto " + hex.EncodeToString(h.Sum(nil))[:4] + "›"
}

func (t capper) cap(d []byte, typ string) (string, error) {
	if typ == "json" {
		var v any
		x := json.NewDecoder(bytes.NewReader(d))
		x.UseNumber()
		if err := x.Decode(&v); err != nil {
			return "", err
		}
		var b bytes.Buffer
		j := json.NewEncoder(&b)
		j.SetEscapeHTML(false)
		j.SetIndent("", " ")
		err := j.Encode(t.json(v))
		return strings.TrimRight(b.String(), "\n"), err
	}
	s := strings.ToValidUTF8(string(d), "�")
	s = hostSNMP.ReplaceAllStringFunc(s, func(m string) string {
		p := hostSNMP.FindStringSubmatch(m)
		return p[1] + " " + t.brand(m)
	})
	s = authentication.ReplaceAllStringFunc(s, func(m string) string {
		p := authentication.FindStringSubmatch(m)
		return p[1] + " " + t.brand(m)
	})
	s = inURL.ReplaceAllStringFunc(s, func(m string) string { return "://" + t.brand(m) + "@" })
	return iosSecret.ReplaceAllStringFunc(s, func(m string) string {
		p := iosSecret.FindStringSubmatch(m)
		return p[1] + " " + t.brand(m)
	}), nil
}

func (t capper) json(x any) any {
	switch v := x.(type) {
	case map[string]any:
		r := make(map[string]any, len(v))
		for k, and := range v {
			if jsonSecret.MatchString(k) {
				j, _ := json.Marshal(and)
				r[k] = t.brand(string(j))
			} else {
				r[k] = t.json(and)
			}
		}
		return r
	case []any:
		r := make([]any, len(v))
		for i, and := range v {
			r[i] = t.json(and)
		}
		return r
	case string: // una URL con usuario:contraseña dentro de un valor (B12)
		return inURL.ReplaceAllStringFunc(v, func(m string) string { return "://" + t.brand(m) + "@" })
	}
	return x
}
