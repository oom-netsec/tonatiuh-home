package bootstrap

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The house's UTC offset is house data: no test, fixture, example or doc in backend/ uses it as its fixed zone. Asia/Kolkata (+05:30)
// or Etc/GMT-9 instead. Data recorded from 0.3 (testdata/v03…) is left as it came.
func TestNoHouseZone(t *testing.T) {
	house := regexp.MustCompile(`GMT\+6\b|UTC-6\b|-06:00|FixedZone\([^,]*, *-6 *\* *3600\)`)
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), "v03") || d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if ext := filepath.Ext(p); ext != ".go" && ext != ".md" && ext != ".json" && ext != ".yaml" && ext != ".jsonl" && ext != ".txt" {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if loc := house.FindIndex(b); loc != nil && !strings.HasSuffix(p, "zone_test.go") {
			t.Errorf("%s: %q", p, b[loc[0]:loc[1]])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
