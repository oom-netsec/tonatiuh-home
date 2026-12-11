package inventory

import (
	"context"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
)

func s(t string) *string { return &t }

func TestTokenOutboundAndRound(t *testing.T) {
	v, b := file(t)
	a := Actor{Who: "admin", Since: "192.0.2.9"}
	e, err := v.Create(t.Context(), a, New{Name: "Switch", Type: "switch"})
	if err != nil {
		t.Fatal(err)
	}
	if n := profilesAccount(t, b); n != 0 {
		t.Error("without a profile nothing is saved", n)
	}
	e, err = v.Edit(t.Context(), a, e.ID, e.Revision, &New{Name: "Switch", Type: "switch", Token: NewToken{Serial: s(" EJ1 "), Purchase: s("2025-03-01"), Warranty: s("2027-03-01"), Labels: &[]string{"Sala", " sala ", "red  de   casa"},
		Documents: &[]Document{{"Manual", "link", "https://ejemplo.invalid/m"}, {"Nota", "note", "uno\ndos"}}}})
	if err != nil || e.Serial != "EJ1" || strings.Join(e.Labels, "|") != "Sala|red de casa" || len(e.Documents) != 2 {
		t.Fatalf("%v %+v", err, e)
	}
	l, err := v.Revisions(t.Context(), "device", e.ID, 0, 1)
	if err != nil || l[0].Summary != "Changed serial, purchase, warranty, labels, documents of Switch" {
		t.Error(err, l[0].Summary)
	}
	x, err := v.Written(t.Context(), e, "serial", "softwareVersion")
	if err != nil || x["serial"].Who != "admin" || x["softwareVersion"].Who != "" {
		t.Error(x, err)
	}
	// what is not sent doesn't change; what is empty is removed
	e, err = v.Edit(t.Context(), Actor{Who: "otra"}, e.ID, e.Revision, &New{Name: "Switch 2", Type: "switch"})
	if err != nil || e.Serial != "EJ1" || e.Purchase == "" {
		t.Fatalf("%v %+v", err, e)
	}
	if x, err := v.Written(t.Context(), e, "serial"); err != nil || x["serial"].Who != "admin" {
		t.Error("whoever set it set it", x, err)
	}
	if err := v.reload(t.Context()); err != nil || v.Snapshot().Device(e.ID).Serial != "EJ1" {
		t.Error("not saved", err)
	}
	e, err = v.Edit(t.Context(), a, e.ID, e.Revision, &New{Name: "Switch 2", Type: "switch", Token: NewToken{Serial: s(""), Purchase: s(""), Warranty: s(""), Labels: &[]string{}, Documents: &[]Document{}}})
	if err != nil || e.Serial != "" || e.Labels != nil || profilesAccount(t, b) != 0 {
		t.Fatalf("%v %+v", err, e)
	}
	// it is undone like everything else
	l, _ = v.Revisions(t.Context(), "device", e.ID, 0, 1)
	if _, err := v.Undo(t.Context(), a, l[0].ID); err != nil || v.Snapshot().Device(e.ID).Serial != "EJ1" || len(v.Snapshot().Device(e.ID).Documents) != 2 {
		t.Error(err)
	}
	if err := v.Delete(t.Context(), a, e.ID, "Switch 2"); err != nil || profilesAccount(t, b) != 0 {
		t.Error("deleted, it leaves no profile", err)
	}
	l, _ = v.Revisions(t.Context(), "device", e.ID, 0, 1)
	if _, err := v.Undo(t.Context(), a, l[0].ID); err != nil || v.Snapshot().Device(e.ID).Serial != "EJ1" {
		t.Error(err)
	}
}

func TestInvalidToken(t *testing.T) {
	length := strings.Repeat("x", 25)
	many, docs := []string{}, []Document{}
	for i := range 13 {
		many = append(many, string(rune('a'+i)))
		docs = append(docs, Document{"t", "note", "x"})
	}
	link := func(u string) NewToken { return NewToken{Documents: &[]Document{{"t", "link", u}}} }
	for n, x := range map[string]struct {
		f       NewToken
		keyName string
	}{
		"long serial":       {f: NewToken{Serial: s(strings.Repeat("x", 65))}, keyName: "error.device.until"},
		"control":           {f: NewToken{SoftwareVersion: s("a\x00b")}, keyName: "error.device.control"},
		"February 30":       {f: NewToken{Purchase: s("2026-02-30")}, keyName: "error.profile.date"},
		"warranty before":   {f: NewToken{Purchase: s("2026-02-02"), Warranty: s("2026-02-01")}, keyName: "error.profile.warranty"},
		"empty label":       {f: NewToken{Labels: &[]string{"  "}}, keyName: "error.profile.label"},
		"long label":        {f: NewToken{Labels: &[]string{length}}, keyName: "error.profile.label"},
		"label control":     {f: NewToken{Labels: &[]string{"a\tb"}}, keyName: "error.profile.label"},
		"labels":            {f: NewToken{Labels: &many}, keyName: "error.profile.labels"},
		"documents":         {f: NewToken{Documents: &docs}, keyName: "error.profile.documents"},
		"without title":     {f: NewToken{Documents: &[]Document{{" ", "note", "x"}}}, keyName: "error.profile.document"},
		"another type":      {f: NewToken{Documents: &[]Document{{"t", "file", "x"}}}, keyName: "error.profile.document"},
		"without value":     {f: NewToken{Documents: &[]Document{{"t", "note", "\n"}}}, keyName: "error.profile.document"},
		"javascript":        {f: link("javascript:alert(1)"), keyName: "error.profile.link"},
		"data":              {f: link("data:text/html,x"), keyName: "error.profile.link"},
		"file":              {f: link("file:///etc/passwd"), keyName: "error.profile.link"},
		"with a key":        {f: link("https://u:p@ejemplo.invalid"), keyName: "error.profile.link"},
		"http to internet":  {f: link("http://ejemplo.invalid/"), keyName: "error.profile.link"},
		"http to other IP":  {f: link("http://203.0.113.9/"), keyName: "error.profile.link"},
		"without host":      {f: link("https:///x"), keyName: "error.profile.link"},
		"with quotes":       {f: link(`https://ejemplo.invalid/"x`), keyName: "error.profile.link"},
		"decimal IP":        {f: link("http://134744072/"), keyName: "error.profile.link"},
		"hex IP":            {f: link("http://0x08080808/"), keyName: "error.profile.link"},
		"octal IP":          {f: link("http://010.8.8.8/"), keyName: "error.profile.link"},
		"short IP":          {f: link("http://10.1/"), keyName: "error.profile.link"},
		"ideographic dot":   {f: link("http://example。com/"), keyName: "error.profile.link"},
		"encoded dot":       {f: link("http://example%E3%80%82com/"), keyName: "error.profile.link"},
		"public IP .local":  {f: link("http://8.8.8.8.local/"), keyName: "error.profile.link"},
		"digits only .lan":  {f: link("http://12345.lan/"), keyName: "error.profile.link"},
		"ñ in the name":     {f: link("http://cámara.local/"), keyName: "error.profile.link"},
		"https ideographic": {f: link("https://example。com/"), keyName: "error.profile.link"},
		"https encoded":     {f: link("https://example%E3%80%82com/"), keyName: "error.profile.link"},
		"several .local":    {f: link("http://a.b.local/"), keyName: "error.profile.link"},
	} {
		var f Token
		err := x.f.apply(&f)
		if g := fault.From(err); g == nil || g.Text.Key != x.keyName {
			t.Errorf("%s: %v", n, err)
		}
	}
	for _, u := range []string{"https://ejemplo.invalid/a?b=c#d", "http://192.168.1.1/", "http://equipo.local:8080/x", "http://device/x", "http://router.lan", "https://[fd00::1]/", "http://10.0.0.1:8080/x", "http://nas-1.local/"} {
		var f Token
		if err := link(u).apply(&f); err != nil {
			t.Error(u, err)
		}
	}
}

func TestDaysOfWarranty(t *testing.T) {
	z, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 20, 0, 0, 0, time.UTC) // over there (+05:30) it is already December 2
	for g, q := range map[string]int{"2026-12-02": 0, "2026-12-25": 23, "2026-12-01": -1, "2027-12-02": 365} {
		if n := (Token{Warranty: g}).WarrantyDays(now, z); n == nil || *n != q {
			t.Error(g, n)
		}
	}
	if (Token{}).WarrantyDays(now, z) != nil {
		t.Error("without a date there are no days")
	}
}

// What belongs to the hardware stays with the hardware.
func TestTokenToReplace(t *testing.T) {
	v, _ := file(t)
	a := Actor{Who: "admin"}
	e, err := v.Create(t.Context(), a, New{Name: "AP", Type: "ap", MACs: &[]string{"00:00:5e:00:53:04"}, Token: NewToken{Serial: s("EJ4"), Warranty: s("2027-01-01"), SoftwareVersion: s("1"), Labels: &[]string{"sala"}, Documents: &[]Document{{"t", "note", "x"}}}})
	if err != nil {
		t.Fatal(err)
	}
	n, err := v.Replace(t.Context(), a, e.ID, "00:00:5e:00:53:44", func(string) (Seen, bool) { return Seen{}, true })
	if err != nil || n.Serial+n.Warranty+n.SoftwareVersion != "" || len(n.Documents) != 0 || len(n.Labels) != 1 {
		t.Fatalf("%v %+v", err, n)
	}
	if x := v.Snapshot().Device(e.ID); x.Serial != "EJ4" || len(x.Documents) != 1 {
		t.Errorf("%+v", x)
	}
}

func TestDamagedToken(t *testing.T) {
	v, b := file(t)
	e, err := v.Create(t.Context(), Actor{Who: "x"}, New{Name: "Uno", Type: "tv", Token: NewToken{Serial: s("1")}})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Tx(t.Context(), func(tx db.Querier) error {
		_, err := tx.ExecContext(context.Background(), "UPDATE settings SET value = '{' WHERE key = ?", tokenKey+e.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := v.reload(t.Context()); err != nil || v.Snapshot().Device(e.ID).Serial != "" {
		t.Error(err)
	}
}

func profilesAccount(t *testing.T, b *db.Base) (n int) {
	t.Helper()
	if err := b.Reads().QueryRowContext(t.Context(), "SELECT COUNT(*) FROM settings WHERE key LIKE 'profile %'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func file(t *testing.T) (*Inventory, *db.Base) {
	t.Helper()
	v, _, _ := open(t)
	return v, v.b
}
