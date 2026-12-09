// Package syslogred recibe, guarda y lee el syslog de los equipos de red, con el mismo formato y límites que tenía rsyslog:
// <carpeta>/<equipo>/<AAAA-MM>/<AAAA-MM-DD>.jsonl (los días cerrados, .jsonl.zst).
package syslogd

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxMessage     = 8 << 10
	byWindow       = 300
	window         = 10 * time.Second
	maxSev         = 6 // el 7 (debug) no se guarda
	days           = 183
	bytesLimit     = 2 << 30
	limitDay       = 32 << 20 // por emisor: el cupo por ventana solo no acota el disco
	byConfigMinute = ByConfigMinute
	emptyEvery     = 30 * time.Second // menos desgaste de la SD: si se va la luz, se pierden hasta 30 s
	idleForZ       = 2 * time.Hour
)

// maxConfig: hasta aquí un datagrama cuenta como CONFIG_I (uno de verdad mide menos de 300 bytes); más largo, va al cupo normal y a su
// tope de bytes del día.
const maxConfig = 1 << 10

// PorMinutoConfig: CONFIG_I por emisor y por minuto; una ráfaga solo ciega ese minuto.
const ByConfigMinute = 60

// Mensaje es un renglón guardado.
type Message struct {
	Received string `json:"recibido"`
	Device   string `json:"equipo"`
	IP       string `json:"ip"`
	Facility string `json:"facilidad"`
	Severity int    `json:"severidad"`
	Level    string `json:"nivel"`
	Cisco    string `json:"cisco"`
	Text     string `json:"texto"`
	Raw      string `json:"crudo"`
}

// Cuando se recibió; cero si el renglón está dañado.
func (m Message) When() time.Time {
	t, _ := time.Parse(time.RFC3339Nano, m.Received)
	return t
}

var (
	facilities = []string{"kern", "user", "mail", "daemon", "auth", "syslog", "lpr", "news", "uucp", "cron", "authpriv", "ftp", "ntp", "audit", "alert", "clock",
		"local0", "local1", "local2", "local3", "local4", "local5", "local6", "local7"}
	levels = []string{"emerg", "alert", "crit", "err", "warning", "notice", "info", "debug"}
	cisco  = regexp.MustCompile(`%([A-Z0-9_]+-[0-7]-[A-Z0-9_]+)(?:: ?(.*))?`)
)

// Interpretar un datagrama. Falso si no se guarda.
func Parse(d []byte, ip, device string, t time.Time) (Message, bool) {
	if len(d) > maxMessage {
		d = d[:maxMessage]
	}
	s := string(d)
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "?")
	}
	pri, rest := 13, s // sin PRI: user.notice
	if strings.HasPrefix(s, "<") {
		if i := strings.IndexByte(s, '>'); i > 1 && i < 5 {
			if n, err := strconv.Atoi(s[1:i]); err == nil && n >= 0 && n < len(facilities)*8 {
				pri, rest = n, s[i+1:]
			}
		}
	}
	if pri%8 > maxSev {
		return Message{}, false
	}
	m := Message{Received: t.Format("2006-01-02T15:04:05.000000-07:00"), Device: device, IP: ip, Facility: facilities[pri/8], Severity: pri % 8, Level: levels[pri%8], Raw: strings.TrimRight(rest, "\n")}
	if x := cisco.FindStringSubmatch(m.Raw); x != nil {
		m.Cisco, m.Text = x[1], x[2]
	}
	return m, true
}
