package home

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// covers: an ACL pattern (with + and #) lets a client read everything a subscription filter matches.
func covers(pattern, filter string) bool {
	p, f := strings.Split(pattern, "/"), strings.Split(filter, "/")
	for i, x := range p {
		switch {
		case x == "#":
			return true
		case i >= len(f):
			return false
		case x == "+" || x == f[i]:
		default:
			return false
		}
	}
	return len(p) == len(f)
}

// Audit 0.4 (M3): the broker's ACL (release/images/mosquitto/acl, Release's) lets the collector's user read every topic the agents
// module subscribes to; with a denied one, mosquitto answers SUBACK 0x80 and the agents were never heard.
func TestBrokerACLLetsTheCollectorRead(t *testing.T) {
	acl := filepath.Join("..", "..", "..", "..", "release", "images", "mosquitto", "acl")
	d, err := os.ReadFile(acl)
	if err != nil {
		t.Fatal(err)
	}
	var reads []string
	user := ""
	for _, l := range strings.Split(string(d), "\n") {
		f := strings.Fields(l)
		switch {
		case len(f) == 2 && f[0] == "user":
			user = f[1]
		case len(f) == 3 && f[0] == "topic" && (f[1] == "read" || f[1] == "readwrite") && user == "recolector":
			reads = append(reads, f[2])
		}
	}
	for _, topic := range []string{AgentsTopic, AgentsTopicV1} {
		ok := false
		for _, p := range reads {
			ok = ok || covers(p, topic)
		}
		if !ok {
			t.Errorf("the collector subscribes to %s and the ACL lets it read only %v", topic, reads)
		}
	}
	for p, want := range map[[2]string]bool{{"tonatiuh/agent/#", "tonatiuh/agent/+/state"}: true, {"tonatiuh/agente/#", "tonatiuh/agent/+/state"}: false,
		{"tonatiuh/agent/+/state", "tonatiuh/agent/+/state"}: true, {"tonatiuh/agent/x/state", "tonatiuh/agent/+/state"}: false} {
		if covers(p[0], p[1]) != want {
			t.Errorf("%v", p)
		}
	}
}
