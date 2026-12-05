package main

import (
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"tonatiuh/backend/internal/conector"
	"tonatiuh/backend/internal/controlador"
)

// conectores.yaml dice qué usa el ejecutor para escribir; aquí se comprueba contra lo que de verdad lee, para que el paso por conectores no
// cambie ni apague nada del ejecutor (el bloqueo del Wi-Fi está encendido en el servidor).
func TestLoQueDiceConectoresEsLoQueLeeElEjecutor(t *testing.T) {
	var campos, secretos []string
	for _, f := range conector.Lista() {
		if (len(f.Escribe) > 0) != (f.Configuracion["ejecutor"] != nil) {
			t.Errorf("%s: escribe %v y configuración del ejecutor %v", f.ID, f.Escribe, f.Configuracion["ejecutor"])
		}
		for c := range f.Configuracion["ejecutor"] {
			campos = append(campos, c)
		}
		secretos = append(secretos, f.Secretos["ejecutor"]...)
	}
	var tiene []string
	var recorrer func(reflect.Type, string)
	recorrer = func(t reflect.Type, antes string) {
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		for i := range t.NumField() {
			n, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
			tiene = append(tiene, antes+n)
			if t.Field(i).Type.Kind() == reflect.Pointer && t.Field(i).Type.Elem().Kind() == reflect.Struct && t.Field(i).Type.Elem().PkgPath() == "" {
				recorrer(t.Field(i).Type, antes+n+".")
			}
		}
	}
	recorrer(reflect.TypeFor[config](), "")
	for _, c := range campos {
		if !slices.Contains(tiene, c) {
			t.Errorf("conectores.yaml nombra %s y ejecutor.json no lo tiene (%v)", c, tiene)
		}
	}
	codigo := ""
	for _, a := range []string{"main.go", "../../internal/bambu/cuenta.go"} {
		d, err := os.ReadFile(a)
		if err != nil {
			t.Fatal(err)
		}
		codigo += string(d)
	}
	leidos := []string{controlador.ArchivoLlave, controlador.ArchivoUsuario, controlador.ArchivoHuella, controlador.ArchivoIntocables}
	for _, m := range regexp.MustCompile(`s\["([A-Z_]+)"\]`).FindAllStringSubmatch(codigo, -1) {
		leidos = append(leidos, m[1])
	}
	slices.Sort(secretos)
	slices.Sort(leidos)
	if !slices.Equal(slices.Compact(secretos), slices.Compact(leidos)) {
		t.Errorf("secretos del ejecutor: conectores.yaml %v, el código %v", secretos, leidos)
	}
}
