// Package backups keeps the devices' configurations and compares them whole. They carry passwords: on screen they are covered.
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
	// lines that change by themselves in the switch's config: they don't count as a change
	noise = regexp.MustCompile(`(?m)^(! (Last configuration change|NVRAM config last updated)|Current configuration|Using \d+ out of|Building configuration|ntp clock-period).*\n?`)
	// the running one carries the whole certificate and the startup one doesn't
	certificate = regexp.MustCompile(`(?m)^( certificate self-signed \S+)[^\n]*\n(?:  [0-9A-F ]+\n)*(?:\s+quit\n)?`)
	iosSecret   = regexp.MustCompile(`(?im)\b(secret|password|passwd|community-map|community|key-string|psk|passphrase|key|auth(?:entication)? (?:md5|sha)|priv(?:acy)? (?:des|3des|aes)(?: \d+)?)\b((?:[ \t](?:\d|ascii|hex))*[ \t]+\S.*)$`)
	// HSRP, VRRP and NHRP: the password goes right after «authentication»
	authentication = regexp.MustCompile(`(?im)^(\s*(?:standby(?: \d+)?|vrrp \d+|ip nhrp) authentication(?: text)?)[ \t]+(\S.*)$`)
	hostSNMP       = regexp.MustCompile(`(?im)^(\s*snmp-server host \S+)[ ]+(\S.*)$`) // the community goes loose at the end
	inURL          = regexp.MustCompile(`://[^\s/@:]+:[^\s/@]+@`)
	jsonSecret     = regexp.MustCompile(`(?i)secret|passw|passphrase|psk|community|(^|[-:])keys?($|-string|-material)|credential|token`)
)

// capper marks each secret with a short fingerprint that only serves to see whether it changed: the salt is new on every start.
type capper struct{ out []byte }

func newCapper() capper {
	s := make([]byte, 32)
	_, _ = rand.Read(s)
	return capper{s}
}

func (t capper) brand(v string) string {
	h := hmac.New(sha256.New, t.out)
	h.Write([]byte(v))
	return "‹hidden " + hex.EncodeToString(h.Sum(nil))[:4] + "›"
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
		for k, y := range v {
			if jsonSecret.MatchString(k) {
				j, _ := json.Marshal(y)
				r[k] = t.brand(string(j))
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
	case string: // a URL with user:password inside a value (B12)
		return inURL.ReplaceAllStringFunc(v, func(m string) string { return "://" + t.brand(m) + "@" })
	}
	return x
}
