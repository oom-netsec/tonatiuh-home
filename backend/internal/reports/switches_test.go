package reports

import (
	"testing"
	"time"

	"tonatiuh/backend/internal/syslogd"
)

// Enlaces y reinicios del switch salen solo del syslog del principal: otro switch con los mismos nombres de puerto no se mezcla.
func TestOnlySyslogMainOfIsOfSwitch(t *testing.T) {
	m := func(device, cisco, text string) syslogd.Message {
		return syslogd.Message{Received: time.Unix(1_800_000_000, 0).UTC().Format(time.RFC3339), Device: device, Cisco: cisco, Text: text}
	}
	in, restarts, _ := readMessages([]syslogd.Message{
		m("sotano", "LINK-3-UPDOWN", "Interface GigabitEthernet0/9, changed state to down"), m("sotano", "SYS-5-RESTART", "System restarted --"),
		m("switch", "LINK-3-UPDOWN", "Interface GigabitEthernet0/5, changed state to down"), m("switch", "SYS-5-RESTART", "System restarted --"),
	})
	if len(in) != 1 || in[0].port != "Gi0/5" || len(restarts) != 1 {
		t.Error(in, restarts)
	}
}
