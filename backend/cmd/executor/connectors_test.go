package main

import (
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"tonatiuh/backend/internal/connector"
	"tonatiuh/backend/internal/controller"
)

// connectors.yaml says what the executor uses to write; here it is checked against what it really reads, so that going through connectors
// neither changes nor turns off anything in the executor (Wi-Fi blocking is on in the server).
func TestThatSaysConnectorsIsThatReadsExecutor(t *testing.T) {
	var fields, secrets []string
	for _, f := range connector.List() {
		if (len(f.Writes) > 0) != (f.Configuration["executor"] != nil) {
			t.Errorf("%s: writes %v and executor configuration %v", f.ID, f.Writes, f.Configuration["executor"])
		}
		for c := range f.Configuration["executor"] {
			fields = append(fields, c)
		}
		secrets = append(secrets, f.Secrets["executor"]...)
	}
	var has []string
	var walk func(reflect.Type, string)
	walk = func(t reflect.Type, before string) {
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		for i := range t.NumField() {
			n, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
			has = append(has, before+n)
			if t.Field(i).Type.Kind() == reflect.Pointer && t.Field(i).Type.Elem().Kind() == reflect.Struct && t.Field(i).Type.Elem().PkgPath() == "" {
				walk(t.Field(i).Type, before+n+".")
			}
		}
	}
	walk(reflect.TypeFor[config](), "")
	for _, c := range fields {
		if !slices.Contains(has, c) {
			t.Errorf("connectors.yaml names %s and executor.json does not have it (%v)", c, has)
		}
	}
	code := ""
	for _, a := range []string{"main.go", "../../internal/bambu/account.go"} {
		d, err := os.ReadFile(a)
		if err != nil {
			t.Fatal(err)
		}
		code += string(d)
	}
	readItems := []string{controller.KeyFile, controller.UserFile, controller.FingerprintFile, controller.UntouchablesFile}
	for _, m := range regexp.MustCompile(`s\["([A-Z_]+)"\]`).FindAllStringSubmatch(code, -1) {
		readItems = append(readItems, m[1])
	}
	slices.Sort(secrets)
	slices.Sort(readItems)
	if !slices.Equal(slices.Compact(secrets), slices.Compact(readItems)) {
		t.Errorf("executor secrets: connectors.yaml %v, the code %v", secrets, readItems)
	}
}
