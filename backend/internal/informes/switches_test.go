package informes

import (
	"testing"
	"time"

	"tonatiuh/backend/internal/syslogred"
)

// Enlaces y reinicios del switch salen solo del syslog del principal: otro switch con los mismos nombres de puerto no se mezcla (1.12).
func TestSoloElSyslogDelPrincipalEsDelSwitch(t *testing.T) {
	m := func(equipo, cisco, texto string) syslogred.Mensaje {
		return syslogred.Mensaje{Recibido: time.Unix(1_800_000_000, 0).UTC().Format(time.RFC3339), Equipo: equipo, Cisco: cisco, Texto: texto}
	}
	en, reinicios, _ := leerMensajes([]syslogred.Mensaje{
		m("sotano", "LINK-3-UPDOWN", "Interface GigabitEthernet0/9, changed state to down"), m("sotano", "SYS-5-RESTART", "System restarted --"),
		m("switch", "LINK-3-UPDOWN", "Interface GigabitEthernet0/5, changed state to down"), m("switch", "SYS-5-RESTART", "System restarted --"),
	})
	if len(en) != 1 || en[0].puerto != "Gi0/5" || len(reinicios) != 1 {
		t.Error(en, reinicios)
	}
}
