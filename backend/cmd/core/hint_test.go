package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Verification 0.4 (VN3): the archives hint names a section the installation guide really has, in both languages.
func TestArchivesHintNamesARealSection(t *testing.T) {
	quoted := regexp.MustCompile(`[“«]([^”»]+)[”»]`)
	for _, c := range []struct{ texts, key, guide string }{
		{"../../../contract/texts/en.yaml", "finding.archives.review:", "../../../docs/installation.md"},
		{"../../../contract/texts/es.yaml", "finding.archives.review:", "../../../docs/es/instalacion.md"},
	} {
		d, _ := os.ReadFile(c.texts)
		g, _ := os.ReadFile(c.guide)
		var line string
		for _, l := range strings.Split(string(d), "\n") {
			if strings.HasPrefix(l, c.key) {
				line = l
			}
		}
		m := quoted.FindStringSubmatch(line)
		if m == nil || !strings.Contains(string(g), "## "+m[1]+"\n") {
			t.Errorf("%s: %q names no section of %s", c.texts, line, c.guide)
		}
	}
}
