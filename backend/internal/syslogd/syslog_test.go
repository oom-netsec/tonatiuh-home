package syslogd

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/reading"
)

var ctx = context.Background()

func TestParse(t *testing.T) {
	t0 := time.Date(2026, 11, 20, 21, 3, 11, 402_000_000, time.FixedZone("", 5*3600+1800))
	m, ok := Parse([]byte("<187>123: *Nov 20 21:03:11.398: %LINK-3-UPDOWN: Interface GigabitEthernet0/5, changed state to up\n"), "192.0.2.2", "switch", t0)
	if !ok || m.Facility != "local7" || m.Severity != 3 || m.Level != "err" || m.Cisco != "LINK-3-UPDOWN" || m.Text != "Interface GigabitEthernet0/5, changed state to up" ||
		m.Raw != "123: *Nov 20 21:03:11.398: %LINK-3-UPDOWN: Interface GigabitEthernet0/5, changed state to up" || !m.When().Equal(t0) {
		t.Fatalf("%+v", m)
	}
	if _, ok := Parse([]byte("<191>debug"), "", "x", t0); ok {
		t.Fatal("stored debug")
	}
	for _, d := range []string{"", "<", "<>", "<999>x", "<-1>x", "sin pri", "\xff\xfe", strings.Repeat("a", 9000)} {
		m, ok := Parse([]byte(d), "", "x", t0)
		if _, err := json.Marshal(m); err != nil || (ok && len(m.Raw) > maxMessage) {
			t.Fatalf("%q", d)
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte("<187>%A-1-B: x"))
	f.Fuzz(func(t *testing.T, d []byte) { Parse(d, "i", "e", time.Unix(0, 0)) })
}

func receive(t *testing.T, orders reading.Orders, now func() time.Time, f func(net.Conn)) (string, *Receiver) {
	t.Helper()
	c, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r := &Receiver{Folder: t.TempDir(), Now: now}
	cx, end := context.WithCancel(ctx)
	ready := make(chan error, 1)
	go func() { ready <- r.serve(cx, c, func() reading.Orders { return orders }, func(any, error) {}) }()
	s, err := net.Dial("udp4", c.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	f(s)
	time.Sleep(200 * time.Millisecond)
	end()
	if err := <-ready; err != nil {
		t.Fatal(err)
	}
	return r.Folder, r
}

func TestReceiverOnlySenders(t *testing.T) {
	today := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	o := reading.Orders{Senders: []reading.Sender{{IP: "127.0.0.1", Name: "switch"}}}
	d, _ := receive(t, o, func() time.Time { return today }, func(c net.Conn) {
		for range 400 {
			fmt.Fprint(c, "<189>%LINK-3-UPDOWN: Interface GigabitEthernet0/5, changed state to up") // CONFIG_I does not count in the quota
		}
	})
	b, err := os.ReadFile(filepath.Join(d, "switch/2026-11/2026-11-20.jsonl"))
	if err != nil || strings.Count(string(b), "\n") > byWindow || strings.Count(string(b), "\n") < 1 {
		t.Fatal(strings.Count(string(b), "\n"), err)
	}
	m, err := Between(ctx, d, today.Add(-time.Hour), today.Add(time.Hour), "LINK-3-UPDOWN")
	if err != nil || len(m) != strings.Count(string(b), "\n") || m[0].Device != "switch" {
		t.Fatal(len(m), err)
	}
	for _, o := range []reading.Orders{{}, {Senders: []reading.Sender{{IP: "192.0.2.9", Name: "other"}}}, {Senders: []reading.Sender{{IP: "127.0.0.1", Name: "../fuera"}}}} {
		d, _ := receive(t, o, time.Now, func(c net.Conn) { fmt.Fprint(c, "<189>x") })
		if l, _ := os.ReadDir(d); len(l) != 0 {
			t.Fatal("stored from an unknown sender", l)
		}
	}
}

func write(t *testing.T, d, device string, day time.Time, n int, text string) string {
	t.Helper()
	r := filepath.Join(d, device, day.Format("2006-01"), day.Format("2006-01-02")+".jsonl")
	os.MkdirAll(filepath.Dir(r), 0o755)
	var b strings.Builder
	for i := range n {
		m, _ := Parse([]byte("<190>%"+text), "192.0.2.2", device, day.Add(time.Duration(i)*time.Second))
		j, _ := json.Marshal(m)
		b.Write(append(j, '\n'))
	}
	b.WriteString("{renglón dañado\n")
	os.WriteFile(r, []byte(b.String()), 0o640)
	os.Chtimes(r, day, day)
	return r
}

// An importer that was cut off leaves its temporary file: it is removed once nobody writes to it.
func TestSortTemporaryRemoves(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, "switch/2026-06"), 0o750)
	now := time.Now()
	old, newer, foreign := filepath.Join(d, "switch/2026-06/.previous-123"), filepath.Join(d, "switch/2026-06/.previous-456"), filepath.Join(d, "switch/2026-06/.otro")
	for _, r := range []string{old, newer, foreign} {
		os.WriteFile(r, []byte("x"), 0o600)
	}
	for _, r := range []string{old, foreign} {
		os.Chtimes(r, now, now.Add(-3*time.Hour))
	}
	if err := Sort(d, now, 0, true); err != nil {
		t.Fatal(err)
	}
	for r, remains := range map[string]bool{old: false, newer: true, foreign: true} {
		if _, err := os.Stat(r); (err == nil) != remains {
			t.Error(r, err)
		}
	}
}

func TestSortAndCompressedRead(t *testing.T) {
	d := t.TempDir()
	today := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	yesterday, old, stale := today.AddDate(0, 0, -1), today.AddDate(0, 0, -100), today.AddDate(0, 0, -190)
	write(t, d, "switch", today, 5, "A-6-B: hoy")
	write(t, d, "switch", yesterday, 5, "A-6-B: ayer")
	write(t, d, "ewc", old, 5, "A-6-B: viejo")
	r := write(t, d, "ewc", stale, 5, "A-6-B: rancio")
	os.WriteFile(filepath.Join(d, "LEEME.md"), []byte("x"), 0o644)
	if err := Sort(d, today.AddDate(3, 0, 0), 0, false); err != nil {
		t.Fatal(err)
	}
	if l, _ := filepath.Glob(filepath.Join(d, "*/*/*.jsonl")); len(l) != 4 {
		t.Fatal("removed without trusting the clock", l)
	}
	for range 2 {
		if err := Sort(d, today, 0, true); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(r); err == nil {
		t.Fatal("went past 6 months")
	}
	if z, _ := filepath.Glob(filepath.Join(d, "*/*/*.zst")); len(z) != 2 {
		t.Fatal(z)
	}
	if _, err := os.Stat(filepath.Join(d, "LEEME.md")); err != nil {
		t.Fatal("removed something foreign")
	}
	m, err := Between(ctx, d, old.Add(-time.Hour), today.Add(time.Hour), "A-6-B")
	if err != nil || len(m) != 15 || m[0].Text != "viejo" || m[14].Text != "hoy" {
		t.Fatal(len(m), err)
	}
	if err := sortItems(d, today, 1, true); err != nil {
		t.Fatal(err)
	}
	if m, _ = Between(ctx, d, old, today.Add(time.Hour), "A-6-B"); len(m) != 5 {
		t.Fatal("the limit removes the oldest and never today", len(m))
	}
	if err := Sort("/no/existe", today, 0, true); err != nil {
		t.Fatal(err)
	}
}

func TestRecentPage(t *testing.T) {
	d := t.TempDir()
	today := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	write(t, d, "switch", today, 10, "A-6-B: s")
	write(t, d, "ewc", today, 10, "A-3-B: e")
	write(t, d, "ewc", today.AddDate(0, 0, -1), 10, "A-6-B: e")
	var all []Message
	p := Request{MaxSev: 6, Limit: 7, Days: 7}
	for {
		m, _, err := Recent(ctx, d, today.Add(time.Hour), p)
		if err != nil {
			t.Fatal(err)
		}
		if len(m) == 0 {
			break
		}
		all = append(all, m...)
		u := m[len(m)-1].When()
		if !u.Equal(p.Before) {
			p.Skips = 0
		}
		p.Before = u
		for _, x := range m {
			if x.When().Equal(u) {
				p.Skips++
			}
		}
	}
	if len(all) != 30 {
		t.Fatal(len(all))
	}
	for i := 1; i < len(all); i++ {
		if all[i].When().After(all[i-1].When()) {
			t.Fatal("order")
		}
	}
	if m, _, _ := Recent(ctx, d, today.Add(time.Hour), Request{Sender: "ewc", MaxSev: 6, Limit: 100, Days: 1}); len(m) != 10 {
		t.Fatal(len(m))
	}
	if m, _, err := Recent(ctx, "/no/existe", today, Request{Limit: 1, Days: 1}); err != nil || len(m) != 0 {
		t.Fatal(err)
	}
}

func TestAHugeLineNotHidesRest(t *testing.T) {
	d := t.TempDir()
	today := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	r := filepath.Join(d, "switch", "2026-11", "2026-11-20.jsonl")
	os.MkdirAll(filepath.Dir(r), 0o755)
	var b strings.Builder
	for i, x := range []string{"%A-6-B: uno", "%A-6-B: " + strings.Repeat("<", 8100), "%A-6-B: dos"} {
		m, _ := Parse([]byte(x), "", "switch", today.Add(time.Duration(i)*time.Second))
		j, _ := json.Marshal(m)
		b.Write(append(j, '\n'))
		b.WriteString(strings.Repeat("x", 2*maxLine) + "A-6-B\n")
	}
	os.WriteFile(r, []byte(b.String()), 0o640)
	if m, err := Between(ctx, d, today.Add(-time.Hour), today.Add(time.Hour), "A-6-B"); err != nil || len(m) != 3 || m[2].Text != "dos" {
		t.Fatal(len(m), err)
	}
}

func TestLastOfADayLengthExits(t *testing.T) {
	d := t.TempDir()
	today := time.Date(2026, 11, 20, 0, 0, 0, 0, time.Local)
	r := write(t, d, "switch", today, 1, "A-6-B: x")
	l, _ := os.ReadFile(r)
	m, _ := Parse([]byte("%A-6-B: ultima"), "", "switch", today.Add(20*time.Hour))
	j, _ := json.Marshal(m)
	f, _ := os.Create(r)
	for range 210_000 {
		f.Write(l[:strings.IndexByte(string(l), '\n')+1])
	}
	f.Write(append(j, '\n'))
	f.Close()
	if m, _, err := Recent(ctx, d, today.Add(21*time.Hour), Request{MaxSev: 6, Limit: 1, Days: 1}); err != nil || m[0].Text != "ultima" {
		t.Fatal(m, err)
	}
}

func TestCompressNotLosesDay(t *testing.T) {
	d := t.TempDir()
	today := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	yesterday := today.AddDate(0, 0, -1)
	write(t, d, "switch", yesterday, 50, "A-6-B: antes")
	Sort(d, today, 0, true)
	write(t, d, "switch", yesterday, 3, "A-6-B: despues") // the server started with its clock behind
	view := func() int { m, _ := Between(ctx, d, yesterday.Add(-time.Hour), today, "A-6-B"); return len(m) }
	if view() != 53 {
		t.Fatal("while both exist, both are seen", view())
	}
	if err := Sort(d, today, 0, true); err != nil || view() != 53 {
		t.Fatal(view(), err)
	}
}

func TestSilentReaches(t *testing.T) {
	d := t.TempDir()
	today := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	write(t, d, "switch", today.AddDate(0, 0, -100), 3, "A-3-B: viejo")
	p, rounds, n := Request{MaxSev: 6, Limit: 10, Days: 14}, 0, 0
	for {
		m, continues, err := Recent(ctx, d, today, p)
		if err != nil {
			t.Fatal(err)
		}
		n += len(m)
		if rounds++; continues.IsZero() {
			break
		}
		p.Before = continues
	}
	if n != 3 || rounds > 15 {
		t.Fatal(n, rounds)
	}
}

// Noise from other devices does not silence the switch or the EWC, and a noisy one does not silence the other.
func TestNoiseNotSilencesToSenders(t *testing.T) {
	r := &Receiver{Folder: t.TempDir(), Now: time.Now, files: map[string]*file{}}
	em := []reading.Sender{{IP: "192.0.2.2", Name: "switch"}, {IP: "192.0.2.3", Name: "ewc"}}
	t0 := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	sends := func(ip string, n int) {
		for range n {
			if err := r.arrives([]byte("<189>%A-5-B: x"), &net.UDPAddr{IP: net.ParseIP(ip)}, t0, em); err != nil {
				t.Fatal(err)
			}
		}
	}
	sends("192.0.2.99", 5000)
	sends("192.0.2.3", 5000)
	sends("192.0.2.2", 10)
	r.closeAll()
	m, err := Between(ctx, r.Folder, t0.Add(-time.Hour), t0.Add(time.Hour), "A-5-B")
	n := map[string]int{}
	for _, x := range m {
		n[x.Device]++
	}
	if err != nil || n["switch"] != 10 || n["ewc"] != byWindow || r.dropped.Load() != 5000-byWindow {
		t.Fatal(n, r.dropped.Load(), err)
	}
}

// B5: the per-window quota does not bound the disk (30/s of 8 KB is ~42 GB a day). Each sender has a daily byte limit, which also counts
// what was already in the file at startup.
func TestASenderFullNotDisk(t *testing.T) {
	r := &Receiver{Folder: t.TempDir(), Now: time.Now, files: map[string]*file{}}
	em := []reading.Sender{{IP: "192.0.2.2", Name: "switch"}}
	t0 := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	large := []byte("<189>%A-5-B: " + strings.Repeat("x", maxMessage))
	for i := range limitDay/maxMessage + 500 {
		if err := r.arrives(large, &net.UDPAddr{IP: net.ParseIP("192.0.2.2")}, t0.Add(time.Duration(i)*window/byWindow), em); err != nil {
			t.Fatal(err)
		}
	}
	r.closeAll()
	i, err := os.Stat(filepath.Join(r.Folder, "switch", "2026-11", "2026-11-20.jsonl"))
	if err != nil || i.Size() > limitDay+2*maxMessage {
		t.Fatal(i.Size(), err)
	}
	r2 := &Receiver{Folder: r.Folder, Now: time.Now, files: map[string]*file{}} // another start the same day
	if err := r2.arrives(large, &net.UDPAddr{IP: net.ParseIP("192.0.2.2")}, t0.Add(time.Hour), em); err != nil {
		t.Fatal(err)
	}
	r2.closeAll()
	if k, _ := os.Stat(filepath.Join(r.Folder, "switch", "2026-11", "2026-11-20.jsonl")); k.Size() != i.Size() {
		t.Fatal("started from zero after a restart", k.Size(), i.Size())
	}
}

// B4 (b): a burst with the switch's IP does not drop the real CONFIG_I, neither by the window quota nor by the daily one.
func TestBurstNotDropsConfig(t *testing.T) {
	r := &Receiver{Folder: t.TempDir(), Now: time.Now, files: map[string]*file{}}
	em := []reading.Sender{{IP: "192.0.2.2", Name: "switch"}}
	t0 := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	de := &net.UDPAddr{IP: net.ParseIP("192.0.2.2")}
	noise := []byte("<189>%A-5-B: " + strings.Repeat("x", maxMessage))
	for range limitDay/maxMessage + 500 {
		if err := r.arrives(noise, de, t0, em); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.arrives([]byte("<189>%SYS-5-CONFIG_I: Configured from console by admin on vty0 (192.0.2.9)"), de, t0, em); err != nil {
		t.Fatal(err)
	}
	r.closeAll()
	m, err := Between(ctx, r.Folder, t0.Add(-time.Hour), t0.Add(time.Hour), "SYS-5-CONFIG_I")
	if err != nil || len(m) != 1 {
		t.Fatal(len(m), err)
	}
}

// CONFIG_I has its limit per sender per minute, not per day: a burst of fakes only blinds that minute, another sender's
// is unaffected, and when the limit was hit is recorded (for Health).
func TestLimitOfConfigByMinute(t *testing.T) {
	r := &Receiver{Folder: t.TempDir(), Now: time.Now, files: map[string]*file{}}
	em := []reading.Sender{{IP: "192.0.2.2", Name: "switch"}, {IP: "192.0.2.3", Name: "ewc"}}
	t0 := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	config := func(who string) []byte {
		return []byte("<189>%SYS-5-CONFIG_I: Configured from console by " + who + " on vty0 (192.0.2.9)")
	}
	sends := func(ip, who string, when time.Time) {
		if err := r.arrives(config(who), &net.UDPAddr{IP: net.ParseIP(ip)}, when, em); err != nil {
			t.Fatal(err)
		}
	}
	for range 5000 { // the burst, all in the same minute
		sends("192.0.2.2", "intruso", t0)
	}
	if r.configCapped.Load() != t0.Unix() {
		t.Fatal("did not say it hit the limit", r.configCapped.Load())
	}
	sends("192.0.2.3", "ewc", t0)                    // another sender, the same minute
	sends("192.0.2.2", "admin", t0.Add(time.Minute)) // the real one, the next minute
	r.closeAll()
	m, err := Between(ctx, r.Folder, t0.Add(-time.Hour), t0.Add(time.Hour), "SYS-5-CONFIG_I")
	n := map[string]int{}
	for _, x := range m {
		n[x.Device+" "+strings.Fields(x.Text)[4]]++
	}
	if err != nil || n["switch intruso"] != byConfigMinute || n["ewc ewc"] != 1 || n["switch admin"] != 1 {
		t.Fatal(n, err)
	}
}

// On a day change, that sender's previous-day file is closed as soon as the first message of the new day arrives.
func TestChangeOfDayPreviousCloses(t *testing.T) {
	r := &Receiver{Folder: t.TempDir(), Now: time.Now, files: map[string]*file{}}
	em := []reading.Sender{{IP: "192.0.2.2", Name: "switch"}}
	t0 := time.Date(2026, 11, 20, 23, 59, 50, 0, time.Local)
	de := &net.UDPAddr{IP: net.ParseIP("192.0.2.2")}
	for _, x := range []time.Time{t0, t0.Add(20 * time.Second)} {
		if err := r.arrives([]byte("<189>%A-5-B: x"), de, x, em); err != nil {
			t.Fatal(err)
		}
	}
	if len(r.files) != 1 {
		t.Fatal("still open:", len(r.files))
	}
	r.closeAll()
}

// A real CONFIG_I is under 300 bytes. Only one of up to 1 KB counts as CONFIG_I; a longer one goes to the
// normal quota, with its daily byte limit, so sustained spoofing does not write a GB a day.
func TestConfigLengthGoesToNormalSlot(t *testing.T) {
	r := &Receiver{Folder: t.TempDir(), Now: time.Now, files: map[string]*file{}}
	em := []reading.Sender{{IP: "192.0.2.2", Name: "switch"}}
	t0 := time.Date(2026, 11, 20, 0, 0, 0, 0, time.Local)
	de := &net.UDPAddr{IP: net.ParseIP("192.0.2.2")}
	length := []byte("<189>%SYS-5-CONFIG_I: Configured from console by " + strings.Repeat("x", 4000) + " on vty0")
	for i := range limitDay/4000 + 2000 { // 30 per minute: under the 60/min of a CONFIG_I
		if err := r.arrives(length, de, t0.Add(time.Duration(i)*2*time.Second), em); err != nil {
			t.Fatal(err)
		}
	}
	r.closeAll()
	i, err := os.Stat(filepath.Join(r.Folder, "switch", "2026-11", "2026-11-20.jsonl"))
	if err != nil || i.Size() > limitDay+2*maxMessage {
		t.Fatal("the long one had no byte limit:", i.Size(), err)
	}
	if err := r.arrives([]byte("<189>%SYS-5-CONFIG_I: Configured from console by admin on vty0 (192.0.2.9)"), de, t0.Add(20*time.Hour), em); err != nil {
		t.Fatal(err)
	}
	r.closeAll()
	m, _ := Between(ctx, r.Folder, t0.Add(19*time.Hour), t0.Add(21*time.Hour), "SYS-5-CONFIG_I")
	if len(m) != 1 {
		t.Fatal("the real short one no longer gets in:", len(m))
	}
}

// Audit 0.3: what came from a device that isn't an inventory emitter, or couldn't be read, was dropped without counting it. Now it
// is counted apart (Foreign) and reported with the rest. (Plain UDP syslog can't prove who sent it: that's why only inventory
// emitters are stored at all.)
func TestSyslogForeignAccount(t *testing.T) {
	r := &Receiver{Folder: t.TempDir(), Now: time.Now, files: map[string]*file{}}
	em := []reading.Sender{{IP: "192.0.2.2", Name: "switch"}}
	t0 := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	for range 3 {
		r.arrives([]byte("<189>%A-5-B: x"), &net.UDPAddr{IP: net.ParseIP("192.0.2.99")}, t0, em) // not an emitter
	}
	r.arrives([]byte("<191>debug: x"), &net.UDPAddr{IP: net.ParseIP("192.0.2.2")}, t0, em) // below the stored severity
	r.arrives([]byte("<189>%A-5-B: x"), &net.UDPAddr{IP: net.ParseIP("192.0.2.2")}, t0, em)
	if d := r.data(); d.Foreign != 3 || d.Dropped != 1 || d.Saved != 1 {
		t.Fatalf("%+v", d)
	}
}
