// Package syslogred recibe, guarda y lee el syslog de los equipos de red, con el mismo formato y límites que tenía rsyslog:
// <carpeta>/<equipo>/<AAAA-MM>/<AAAA-MM-DD>.jsonl (los días cerrados, .jsonl.zst).
package syslogred

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxMensaje      = 8 << 10
	porVentana      = 300
	ventana         = 10 * time.Second
	sevMaxima       = 6 // el 7 (debug) no se guarda
	dias            = 183
	topeBytes       = 2 << 30
	topeDia         = 32 << 20 // por emisor: el cupo por ventana solo no acota el disco
	porMinutoConfig = PorMinutoConfig
	vaciarCada      = 30 * time.Second // menos desgaste de la SD: si se va la luz, se pierden hasta 30 s
	quietoParaZ     = 2 * time.Hour
)

// maxConfig: hasta aquí un datagrama cuenta como CONFIG_I (uno de verdad mide menos de 300 bytes); más largo, va al cupo normal y a su
// tope de bytes del día (revisión de 1.16).
const maxConfig = 1 << 10

// PorMinutoConfig: CONFIG_I por emisor y por minuto; una ráfaga solo ciega ese minuto (revisión de 1.16).
const PorMinutoConfig = 60

// Mensaje es un renglón guardado.
type Mensaje struct {
	Recibido  string `json:"recibido"`
	Equipo    string `json:"equipo"`
	IP        string `json:"ip"`
	Facilidad string `json:"facilidad"`
	Severidad int    `json:"severidad"`
	Nivel     string `json:"nivel"`
	Cisco     string `json:"cisco"`
	Texto     string `json:"texto"`
	Crudo     string `json:"crudo"`
}

// Cuando se recibió; cero si el renglón está dañado.
func (m Mensaje) Cuando() time.Time {
	t, _ := time.Parse(time.RFC3339Nano, m.Recibido)
	return t
}

var (
	facilidades = []string{"kern", "user", "mail", "daemon", "auth", "syslog", "lpr", "news", "uucp", "cron", "authpriv", "ftp", "ntp", "audit", "alert", "clock",
		"local0", "local1", "local2", "local3", "local4", "local5", "local6", "local7"}
	niveles = []string{"emerg", "alert", "crit", "err", "warning", "notice", "info", "debug"}
	cisco   = regexp.MustCompile(`%([A-Z0-9_]+-[0-7]-[A-Z0-9_]+)(?:: ?(.*))?`)
)

// Interpretar un datagrama. Falso si no se guarda.
func Interpretar(d []byte, ip, equipo string, t time.Time) (Mensaje, bool) {
	if len(d) > maxMensaje {
		d = d[:maxMensaje]
	}
	s := string(d)
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "?")
	}
	pri, resto := 13, s // sin PRI: user.notice
	if strings.HasPrefix(s, "<") {
		if i := strings.IndexByte(s, '>'); i > 1 && i < 5 {
			if n, err := strconv.Atoi(s[1:i]); err == nil && n >= 0 && n < len(facilidades)*8 {
				pri, resto = n, s[i+1:]
			}
		}
	}
	if pri%8 > sevMaxima {
		return Mensaje{}, false
	}
	m := Mensaje{Recibido: t.Format("2006-01-02T15:04:05.000000-07:00"), Equipo: equipo, IP: ip, Facilidad: facilidades[pri/8], Severidad: pri % 8, Nivel: niveles[pri%8], Crudo: strings.TrimRight(resto, "\n")}
	if x := cisco.FindStringSubmatch(m.Crudo); x != nil {
		m.Cisco, m.Texto = x[1], x[2]
	}
	return m, true
}
