package server

import (
	"encoding/json"
	"os"
	"testing"
)

// An export made by 0.3 (format 1, Spanish names) reads as the same data in format 2.
func TestExportFormat1ReadsAsFormat2(t *testing.T) {
	one, err := os.ReadFile("testdata/export-format1.json")
	if err != nil {
		t.Fatal(err)
	}
	two, err := os.ReadFile("testdata/export-format2.json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := toFormatToday(one)
	if err != nil {
		t.Fatal(err)
	}
	var a, b any
	if json.Unmarshal(got, &a) != nil || json.Unmarshal(two, &b) != nil {
		t.Fatal("not JSON")
	}
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	if string(ja) != string(jb) {
		t.Fatalf("format 1 converted:\n%s\nformat 2:\n%s", ja, jb)
	}
	if same, err := toFormatToday(two); err != nil || string(same) != string(two) {
		t.Fatal("a format-2 file passes untouched", err)
	}
}
