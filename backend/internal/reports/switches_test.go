package reports

import (
	"testing"
	"time"

	"tonatiuh/backend/internal/syslogd"
)

// Switch links and restarts come only from the main switch's syslog: another switch with the same port names is not mixed in.
func TestOnlySyslogMainOfIsOfSwitch(t *testing.T) {
	m := func(device, cisco, text string) syslogd.Message {
		return syslogd.Message{Received: time.Unix(1_800_000_000, 0).UTC().Format(time.RFC3339), Device: device, Cisco: cisco, Text: text}
	}
	en, restarts, _ := readMessages([]syslogd.Message{
		m("sotano", "LINK-3-UPDOWN", "Interface GigabitEthernet0/9, changed state to down"), m("sotano", "SYS-5-RESTART", "System restarted --"),
		m("switch", "LINK-3-UPDOWN", "Interface GigabitEthernet0/5, changed state to down"), m("switch", "SYS-5-RESTART", "System restarted --"),
	})
	if len(en) != 1 || en[0].port != "Gi0/5" || len(restarts) != 1 {
		t.Error(en, restarts)
	}
}
