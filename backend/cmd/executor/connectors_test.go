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

// conectores.yaml dice qué usa el ejecutor para escribir; aquí se comprueba contra lo que de verdad lee, para que el paso por conectores no
// cambie ni apague nada del ejecutor (el bloqueo del Wi-Fi está encendido en el servidor).
func TestThatSaysConnectorsIsThatReadsExecutor(t *testing.T) {
	var fields, secrets []string
	for _, f := range connector.List() {
		if (len(f.Writes) > 0) != (f.Configuration["ejecutor"] != nil) {
			t.Errorf("%s: escribe %v y configuración del ejecutor %v", f.ID, f.Writes, f.Configuration["ejecutor"])
		}
		for c := range f.Configuration["ejecutor"] {
			fields = append(fields, c)
		}
		secrets = append(secrets, f.Secrets["ejecutor"]...)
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
			t.Errorf("conectores.yaml nombra %s y ejecutor.json no lo tiene (%v)", c, has)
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
		t.Errorf("secretos del ejecutor: conectores.yaml %v, el código %v", secrets, readItems)
	}
}
