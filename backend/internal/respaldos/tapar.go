// Package respaldos guarda las configuraciones de los equipos y las compara enteras. Traen contraseñas: en pantalla salen tapadas.
package respaldos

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
	ruido = regexp.MustCompile(`(?m)^(! (Last configuration change|NVRAM config last updated)|Current configuration|Using \d+ out of|Building configuration|ntp clock-period).*\n?`)
	// la running trae el certificado entero y la startup no
	certificado = regexp.MustCompile(`(?m)^( certificate self-signed \S+)[^\n]*\n(?:  [0-9A-F ]+\n)*(?:\s+quit\n)?`)
	secretoIOS  = regexp.MustCompile(`(?im)\b(secret|password|passwd|community-map|community|key-string|psk|passphrase|key|auth(?:entication)? (?:md5|sha)|priv(?:acy)? (?:des|3des|aes)(?: \d+)?)\b((?:[ \t](?:\d|ascii|hex))*[ \t]+\S.*)$`)
	// HSRP, VRRP y NHRP: la contraseña va justo después de «authentication» (1.16)
	autenticacion = regexp.MustCompile(`(?im)^(\s*(?:standby(?: \d+)?|vrrp \d+|ip nhrp) authentication(?: text)?)[ \t]+(\S.*)$`)
	hostSNMP      = regexp.MustCompile(`(?im)^(\s*snmp-server host \S+)[ ]+(\S.*)$`) // la comunidad va suelta al final
	enURL         = regexp.MustCompile(`://[^\s/@:]+:[^\s/@]+@`)
	secretoJSON   = regexp.MustCompile(`(?i)secret|passw|passphrase|psk|community|(^|[-:])keys?($|-string|-material)|credential|token`)
)

// tapador marca cada secreto con una huella corta que solo sirve para ver si cambió: la sal es nueva en cada arranque.
type tapador struct{ sal []byte }

func nuevoTapador() tapador {
	s := make([]byte, 32)
	_, _ = rand.Read(s)
	return tapador{s}
}

func (t tapador) marca(v string) string {
	h := hmac.New(sha256.New, t.sal)
	h.Write([]byte(v))
	return "‹oculto " + hex.EncodeToString(h.Sum(nil))[:4] + "›"
}

func (t tapador) tapar(d []byte, tipo string) (string, error) {
	if tipo == "json" {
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
		return p[1] + " " + t.marca(m)
	})
	s = autenticacion.ReplaceAllStringFunc(s, func(m string) string {
		p := autenticacion.FindStringSubmatch(m)
		return p[1] + " " + t.marca(m)
	})
	s = enURL.ReplaceAllStringFunc(s, func(m string) string { return "://" + t.marca(m) + "@" })
	return secretoIOS.ReplaceAllStringFunc(s, func(m string) string {
		p := secretoIOS.FindStringSubmatch(m)
		return p[1] + " " + t.marca(m)
	}), nil
}

func (t tapador) json(x any) any {
	switch v := x.(type) {
	case map[string]any:
		r := make(map[string]any, len(v))
		for k, y := range v {
			if secretoJSON.MatchString(k) {
				j, _ := json.Marshal(y)
				r[k] = t.marca(string(j))
			} else {
				r[k] = t.json(y)
			}
		}
		return r
	case []any:
		r := make([]any, len(v))
		for i, y := range v {
			r[i] = t.json(y)
		}
		return r
	case string: // una URL con usuario:contraseña dentro de un valor (B12)
		return enURL.ReplaceAllStringFunc(v, func(m string) string { return "://" + t.marca(m) + "@" })
	}
	return x
}
