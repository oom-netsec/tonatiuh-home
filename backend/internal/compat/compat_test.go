package compat

import "testing"

func TestJSONRenamesKeysAndClosedValues(t *testing.T) {
	for _, c := range []struct{ in, out string }{
		{`{"nombre":"Sala","tipo":"camara","etapa":"en_uso"}`, `{"name":"Sala","stage":"in_use","type":"camera"}`},
		// free text keeps its words; only closed vocabularies are translated
		{`{"notas":"cocina nueva","nombre":"apagado"}`, `{"name":"apagado","notes":"cocina nueva"}`},
		// a room's «fondo» is its depth (a number); a floor's is its background image (an object)
		{`{"cuartos":[{"x":1,"y":2,"fondo":300,"puntos":[[0,0]]}],"fondo":{"tipo":"image/png"}}`,
			`{"background":{"type":"image/png"},"rooms":[{"depth":300,"points":[[0,0]],"x":1,"y":2}]}`},
		{`[{"modoIp":"fija"},{"modoIp":"reserva"}]`, `[{"ipMode":"fixed"},{"ipMode":"reservation"}]`},
		{`{"tema":"oro","nivel":"auto"}`, `{"level":"auto","theme":"gold"}`},
		{`{"usuario":"agente-01","tema":"tonatiuh/agente/agente-01/estado"}`, `{"topic":"tonatiuh/agente/agente-01/estado","user":"agente-01"}`},
		{`"texto suelto"`, `"texto suelto"`},
		{``, ``},
	} {
		got, err := JSON(c.in)
		if err != nil || got != c.out {
			t.Errorf("JSON(%s) = %s, %v; want %s", c.in, got, err, c.out)
		}
	}
	if _, err := JSON(`{"roto"`); err == nil {
		t.Error("broken JSON must fail, not be rewritten")
	}
}

func TestMetric(t *testing.T) {
	for in, out := range map[string]string{
		"net.bajada": "net.download", "net.puerta.latencia": "net.gateway.latency", "sw.Gi0/9.entrada": "sw.Gi0/9.in",
		"sw.Gi0/9.poe_uso_w": "sw.Gi0/9.poe_used_w", "ap.Norte.5.uso_canal": "ap.Norte.5.channel_utilization", "ap.Norte.clientes": "ap.Norte.clients",
		"sw.temperatura": "sw.temperature", "host.bajo_voltaje": "host.undervoltage", "eq.0197a.latencia": "eq.0197a.latency", "sw.cpu": "sw.cpu",
		"net.download": "net.download",
	} {
		if got := Metric(in); got != out {
			t.Errorf("Metric(%s) = %s, want %s", in, got, out)
		}
	}
}

func TestSettingKey(t *testing.T) {
	for in, out := range map[string]string{
		"red": "network", "acerca desde": "about since", "version desde": "version since", "ficha 0197": "profile 0197",
		"programada 0197": "scheduled_change 0197", "pared panel Sala": "wall panel Sala", "paneles admin": "panels admin",
		"silencio switch S11": "silence switch S11", "agente 0197": "agent 0197", "bloqueo 0197": "block 0197", "plan Gi0/9": "plan Gi0/9",
		"version 0197": "version 0197", "network": "network", "respaldo_fallas switch": "backup_failures switch",
		"respaldo previo switch/a.cfg": "backup previous switch/a.cfg", "importado abc": "imported abc",
	} {
		if got := SettingKey(in); got != out {
			t.Errorf("SettingKey(%s) = %s, want %s", in, got, out)
		}
	}
}

func TestAuditWhat(t *testing.T) {
	for in, out := range map[string]string{
		"accion: apagar": "action: off", "borrar usuario": "delete user", "auditoría: oír": "audit: unsilence", "inventario: alta": "inventory: enroll",
		"action: off": "action: off", "algo que no se conoce": "algo que no se conoce",
	} {
		if got := AuditWhat(in); got != out {
			t.Errorf("AuditWhat(%s) = %s, want %s", in, got, out)
		}
	}
}

func TestValue(t *testing.T) {
	for in, out := range map[string]string{"apagado": "off", "en_curso": "in_progress", "mac_nueva": "new_mac", "Gi0/9": "Gi0/9"} {
		if got := Value(in); got != out {
			t.Errorf("Value(%s) = %s, want %s", in, got, out)
		}
	}
}
