package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"

	"tonatiuh/backend/internal/reports"
	"tonatiuh/backend/internal/texts"
)

const (
	maxArchives = 64 << 10 // what release's archiving leaves here doesn't reach 1 KB
	maxWarning  = 300
)

// notices is what release leaves for Health (read only), the urgent first.
func notices(folder string, timezone *time.Location) []reports.Finding {
	return slices.Concat(filterWarning(filepath.Join(folder, "filter.json"), timezone), archivesWarning(filepath.Join(folder, "archives.json"), timezone), mqttWarning(filepath.Join(folder, "mqtt.json"), timezone))
}

// readWarning reads a {when, warning} file. Missing, damaged or huge: no warning, and Health goes on. The time is zero if it doesn't carry one.
func readWarning(rpath string) (warning string, when time.Time) {
	f, err := os.OpenFile(rpath, os.O_RDONLY|syscall.O_NONBLOCK, 0) // opening a pipe doesn't wait for a writer
	if err != nil {
		return "", when
	}
	defer f.Close()
	if i, err := f.Stat(); err != nil || !i.Mode().IsRegular() {
		return "", when
	}
	d, err := io.ReadAll(io.LimitReader(f, maxArchives+1))
	if err != nil || len(d) > maxArchives {
		return "", when
	}
	var x struct{ When, Warning string }
	if json.Unmarshal(d, &x) != nil {
		return "", when
	}
	t := []rune(strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, x.Warning)))
	when, _ = time.Parse(time.RFC3339, x.When)
	return string(t[:min(len(t), maxWarning)]), when
}

// filterWarning: what Docker publishes is not filtered by network.
func filterWarning(rpath string, timezone *time.Location) []reports.Finding {
	t, when := readWarning(rpath)
	if t == "" {
		return nil
	}
	h := reports.Finding{Level: "problem", Rule: "filter", Object: "Server network filter", What: t, Review: "On the server, “sudo tonatiuh status”; installation manual"}
	h.Texts = texts.Texts{"object": texts.T("finding.object.filter"), "what": texts.T("finding.filter.what", "warning", t), "review": texts.T("finding.filter.review")}
	if !when.IsZero() {
		h.Review += " (seen on " + when.In(timezone).Format("02/01/2006 15:04") + ")"
		h.Texts = h.Texts.Con("review", texts.T("finding.filter.review_when", "when", when.UTC().Format(time.RFC3339)))
	}
	return []reports.Finding{h}
}

// archivesWarning is what release says about the encrypted archives.
func archivesWarning(rpath string, timezone *time.Location) []reports.Finding {
	t, when := readWarning(rpath)
	if t == "" {
		return nil
	}
	h := reports.Finding{Level: "review", Rule: "archives", Object: "App copies", What: t, Review: "Installation manual, “Restoring a backup”"}
	h.Texts = texts.Texts{"object": texts.T("finding.object.archives"), "what": texts.T("finding.archives.what", "warning", t), "review": texts.T("finding.archives.review")}
	if !when.IsZero() {
		h.Review += " (reported by the " + when.In(timezone).Format("02/01/2006 15:04") + " copy)"
		h.Texts = h.Texts.Con("review", texts.T("finding.archives.review_when", "when", when.UTC().Format(time.RFC3339)))
	}
	return []reports.Finding{h}
}

// mqttWarning: the 8883 certificate (the agents') could not be renewed and expires soon. Release says so, like the filter.
func mqttWarning(rpath string, timezone *time.Location) []reports.Finding {
	t, when := readWarning(rpath)
	if t == "" {
		return nil
	}
	h := reports.Finding{Level: "review", Rule: "mqtt", Object: "Agents MQTT certificate", What: t, Review: "On the server, “sudo tonatiuh status”; installation manual"}
	h.Texts = texts.Texts{"object": texts.T("finding.object.mqtt"), "what": texts.T("finding.mqtt.what", "warning", t), "review": texts.T("finding.filter.review")}
	if !when.IsZero() {
		h.Review += " (seen on " + when.In(timezone).Format("02/01/2006 15:04") + ")"
		h.Texts = h.Texts.Con("review", texts.T("finding.filter.review_when", "when", when.UTC().Format(time.RFC3339)))
	}
	return []reports.Finding{h}
}
