package series

import (
	"testing"

	"tonatiuh/backend/internal/reading"
)

func fromTplink(_, ap string) bool { return ap == reading.APTplink }
func fromEWC(_, ap string) bool    { return ap != reading.APTplink }

func typesOf(ev []Event, mac string) (r []string) {
	for _, e := range ev {
		if e.Object == mac {
			r = append(r, e.Type)
		}
	}
	return r
}

// Every source closes only its own. A TP-Link round doesn't take the controller's clients as gone (not even at startup,
// with its batch first) nor stretch them; a controller round doesn't touch the TP-Link's. Whoever is missing from a good round of its source has left.
func TestEverySourceClosesOnlyIts(t *testing.T) {
	s, open, _ := newOne(t)
	north := reading.Client{MAC: "00:00:5e:00:53:01", AP: "Norte", Band: "5 GHz", Channel: 36, RSSI: -50, SNR: 30}
	tp := reading.Client{MAC: "00:00:5e:00:53:62", AP: reading.APTplink, Band: "5 GHz", RSSI: reading.NoSignal, Mbps: 72}
	s.WiFi(t0, []reading.Client{north})
	if err := s.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	s = open() // the core starts and the TP-Link's batch arrives first, 12 min later
	if ev := s.WiFiOf(t0+720, []reading.Client{tp}, fromTplink); len(typesOf(ev, north.MAC)) != 0 || len(typesOf(ev, tp.MAC)) == 0 {
		t.Fatalf("the TP-Link round touched the controller's client: %+v", ev)
	}
	if ev := s.WiFiOf(t0+780, []reading.Client{north}, fromEWC); len(typesOf(ev, tp.MAC)) != 0 {
		t.Fatalf("the controller round touched the TP-Link's client: %+v", ev)
	}
	if ev := s.WiFiOf(t0+720+900, []reading.Client{}, fromTplink); len(typesOf(ev, tp.MAC)) != 1 || typesOf(ev, tp.MAC)[0] != "disconnected" || len(typesOf(ev, north.MAC)) != 0 {
		t.Fatalf("missing from a good TP-Link round: %+v", ev)
	}
	if ev := s.WiFiOf(t0+720+960, []reading.Client{}, fromEWC); len(typesOf(ev, north.MAC)) != 1 {
		t.Fatalf("missing from a controller round: %+v", ev)
	}
}

// The TP-Link's segments go at its pace: readings every 15 min are a single segment.
func TestSegmentOfTplinkToItsRate(t *testing.T) {
	s, _, _ := newOne(t)
	tp := reading.Client{MAC: "00:00:5e:00:53:62", AP: reading.APTplink, Band: "5 GHz", RSSI: reading.NoSignal, Mbps: 72}
	for i := range int64(4) {
		s.WiFiOf(t0+i*900, []reading.Client{tp}, fromTplink)
	}
	if err := s.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	tr, err := s.FromClient(ctx, tp.MAC, t0, t0+3600)
	if err != nil || len(tr) != 1 || tr[0].Since != t0 || tr[0].Until != t0+2700 {
		t.Fatal(err, tr)
	}
}

// Seen of one MAC, without copying the whole map; the same as in SeenAll.
func TestSeenOfA(t *testing.T) {
	s, _, _ := newOne(t)
	tp := reading.Client{MAC: "00:00:5e:00:53:62", AP: reading.APTplink, Band: "5 GHz", RSSI: reading.NoSignal}
	s.WiFiOf(t0, []reading.Client{tp}, fromTplink)
	s.Switch(t0+60, []reading.Port{{Port: "Gi0/9", State: "up", MACs: []reading.MACPort{{MAC: "00:00:5e:00:53:63"}}}}, "", func(string) bool { return false })
	for _, m := range []string{tp.MAC, "00:00:5e:00:53:63"} {
		v, there := s.Seen(m)
		if w := s.SeenAll()[m]; !there || v != w {
			t.Fatal(m, v, w)
		}
	}
	if v, there := s.Seen(tp.MAC); v.Where != reading.ViaTplink || !there {
		t.Fatal(v)
	}
	if _, there := s.Seen("00:00:5e:00:53:99"); there {
		t.Fatal("one that hasn't been seen")
	}
}
