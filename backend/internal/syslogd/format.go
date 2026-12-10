// Package syslogd receives, stores and reads the network devices' syslog, with the same layout and limits rsyslog had:
// <folder>/<device>/<YYYY-MM>/<YYYY-MM-DD>.jsonl (closed days, .jsonl.zst).
package syslogd

import (
	"encoding/json"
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
	maxSev         = 6 // 7 (debug) is not stored
	days           = 183
	bytesLimit     = 2 << 30
	limitDay       = 32 << 20 // per sender: the per-window quota alone does not bound the disk
	byConfigMinute = ByConfigMinute
	emptyEvery     = 30 * time.Second // less wear on the SD card: a power cut loses up to 30 s
	idleForZ       = 2 * time.Hour
)

// maxConfig: up to this size a datagram counts as CONFIG_I (a real one is under 300 bytes); a longer one goes to the normal quota and its
// daily byte limit.
const maxConfig = 1 << 10

// ByConfigMinute: CONFIG_I per sender per minute; a burst only blinds that minute.
const ByConfigMinute = 60

// Message is a stored line.
type Message struct {
	Received string `json:"received"`
	Device   string `json:"device"`
	IP       string `json:"ip"`
	Facility string `json:"facility"`
	Severity int    `json:"severity"`
	Level    string `json:"level"`
	Cisco    string `json:"cisco"`
	Text     string `json:"text"`
	Raw      string `json:"raw"`
}

// When it was received; zero if the line is damaged.
func (m Message) When() time.Time {
	t, _ := time.Parse(time.RFC3339Nano, m.Received)
	return t
}

// previousMessage is a line as rsyslog and Tonatiuh 0.3 wrote it, with Spanish keys: an external format, read as it is until 1.0.
type previousMessage struct {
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

// decode reads a stored line in either format: 0.4 (English keys) or the previous one.
func decode(l []byte) (Message, error) {
	var m Message
	if err := json.Unmarshal(l, &m); err != nil || m.Received != "" {
		return m, err
	}
	var p previousMessage
	err := json.Unmarshal(l, &p)
	return Message(p), err
}

var (
	facilities = []string{"kern", "user", "mail", "daemon", "auth", "syslog", "lpr", "news", "uucp", "cron", "authpriv", "ftp", "ntp", "audit", "alert", "clock",
		"local0", "local1", "local2", "local3", "local4", "local5", "local6", "local7"}
	levels = []string{"emerg", "alert", "crit", "err", "warning", "notice", "info", "debug"}
	cisco  = regexp.MustCompile(`%([A-Z0-9_]+-[0-7]-[A-Z0-9_]+)(?:: ?(.*))?`)
)

// Parse interprets a datagram. False if it is not stored.
func Parse(d []byte, ip, device string, t time.Time) (Message, bool) {
	if len(d) > maxMessage {
		d = d[:maxMessage]
	}
	s := string(d)
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "?")
	}
	pri, rest := 13, s // no PRI: user.notice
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
