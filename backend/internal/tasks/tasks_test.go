package tasks

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/texts"
	"tonatiuh/backend/internal/texts/catalog"
)

func init() { catalog.Watch() }

func TestTask(t *testing.T) {
	var av []Task
	r := New(time.Now, func(x Task) { av = append(av, x) })
	a := r.Start(Task{Class: Backup, Device: "switch", Name: "Switch", Who: "jefe", Texts: texts.Texts{"name": texts.T("backup.device.switch")}})
	b := r.Start(Task{Class: Light, Device: "x", Name: "3D"})
	a.Step("reading")
	a.Step("reading") // no change, no notice
	if l := r.Current(); len(l) != 2 || l[0].Step != "reading" || l[0].LastsS != 30 || l[0].Phase != "in_progress" || l[0].End != nil || len(av) != 3 {
		t.Fatalf("%+v %d", l, len(av))
	}
	a.Finish(nil, "saved x", texts.T("task.backup.saved", "backup", "x"))
	a.Finish(errors.New("again"), "", texts.Text{})
	a.Step("saving")
	b.Finish(fault.NotAvailable("bambu", "The 3D printer is offline").T("error.bambu.disconnected"), "", texts.Text{})
	if len(r.Current()) != 0 || len(av) != 5 {
		t.Fatal(len(av))
	}
	if x := av[3]; x.Phase != "done" || x.Step != "" || x.End == nil || x.Detail != "saved x" || len(x.Texts) != 2 {
		t.Errorf("%+v", x)
	}
	if x := av[4]; x.Phase != "failed" || catalog.Same(x.Texts, map[string]string{"detail": x.Detail}) != nil {
		t.Errorf("%+v", x)
	}
	c := r.Start(Task{Class: ReadConfig})
	c.Finish(errors.New("password at 192.0.2.1"), "", texts.Text{})
	if x := av[len(av)-1]; strings.Contains(x.Detail, "192") || x.Phase != "failed" {
		t.Errorf("%+v", x)
	}
	if len(av[0].Texts) != 1 {
		t.Error("changed what was already notified")
	}
	var null *Logging
	null.Start(Task{}).Step("x")
	null.Start(Task{}).Finish(nil, "", texts.Text{})
	if null.Current() != nil {
		t.Error()
	}
}

func TestWithoutAddresses(t *testing.T) {
	var last Task
	r := New(time.Now, func(x Task) { last = x })
	for _, e := range []error{
		fault.Device("The switch isn't responding: 192.0.2.2").T("error.switch.not_answering", "reason", "192.0.2.2"),
		fault.Device("Couldn't copy the configuration: 192.0.2.2").T("error.switch.copy", "reason", "192.0.2.2"),
		fault.Device("dial 192.0.2.3").T("error.collector.other", "reason", "dial 192.0.2.3"),
		fault.NotAvailable("bambu", "dial 192.0.2.3").T("error.bambu.other", "reason", "dial 192.0.2.3"),
		fault.Device("dial 192.0.2.3"), errors.New("dial 192.0.2.3"),
	} {
		r.Start(Task{Class: ReadConfig}).Finish(e, "", texts.Text{})
		j, _ := json.Marshal(last)
		if strings.Contains(string(j), "192.0.2") || last.Phase != "failed" || catalog.Same(last.Texts, map[string]string{"detail": last.Detail}) != nil {
			t.Errorf("%s", j)
		}
	}
	v := r.Start(Task{Class: Backup})
	v.Finish(fault.Device("The configuration arrived incomplete").T("error.backup.incomplete"), "", texts.Text{})
	if last.Detail != "The configuration arrived incomplete" {
		t.Error("what is not raw is said", last.Detail)
	}
}

// A panic does not leave a task «in progress» nor say it went well.
func TestPanic(t *testing.T) {
	var av []Task
	r := New(time.Now, func(x Task) { av = append(av, x) })
	func() {
		defer func() { _ = recover() }()
		v := r.Start(Task{Class: Backup})
		defer v.Safe()
		panic("x")
	}()
	v := r.Start(Task{Class: Backup})
	v.Finish(nil, "saved x", texts.T("task.backup.saved", "backup", "x"))
	v.Safe()
	if len(r.Current()) != 0 || len(av) != 4 || av[1].Phase != "failed" || av[3].Phase != "done" {
		t.Fatalf("%+v", av)
	}
}
