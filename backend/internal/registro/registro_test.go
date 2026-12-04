package registro

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

func TestNuncaSaleUnSecreto(t *testing.T) {
	var b bytes.Buffer
	r := Nuevo(&b, slog.LevelInfo, "prueba")
	s := Secreto("muy-secreto-1")
	r.Info("entra", "contrasena", "muy-secreto-2", "X-Pin", "muy-secreto-3", "pin", "muy-secreto-4", "valor", s,
		slog.Group("g", "token", "muy-secreto-5", "ap", "Norte"))
	j, _ := json.Marshal(map[string]any{"s": s})
	todo := b.String() + fmt.Sprint(s) + fmt.Sprintf("%v %+v %#v", s, s, s) + string(j)
	if strings.Contains(todo, "muy-secreto") {
		t.Fatalf("salió un secreto: %s", todo)
	}
	if !strings.Contains(b.String(), "Norte") || s.Valor() != "muy-secreto-1" {
		t.Fatal("se ocultó de más")
	}
}

// Menor (1.16): el filtro también mira el valor: una URL con usuario:contraseña o un «password=…» dentro de un error o un texto.
func TestNiDentroDelValor(t *testing.T) {
	var b bytes.Buffer
	r := Nuevo(&b, slog.LevelInfo, "prueba")
	r.Error("falló", "error", errors.New("dial rtsp://admin:muy-secreto-1@192.0.2.5/x"), "detalle", "usuario=u password=muy-secreto-2", "sin", "token: muy-secreto-3")
	if strings.Contains(b.String(), "muy-secreto") {
		t.Fatalf("salió un secreto: %s", b.String())
	}
	if !strings.Contains(b.String(), "192.0.2.5") || !strings.Contains(b.String(), "usuario=u") {
		t.Fatal("se ocultó de más", b.String())
	}
	b.Reset()
	r.Info("red", "detalle", "ping: 12 ms", "otro", "pin=muy-secreto-4")
	if !strings.Contains(b.String(), "ping: 12 ms") || strings.Contains(b.String(), "muy-secreto") {
		t.Fatal("«pin» va con límite de palabra (revisión de 1.16):", b.String())
	}
}
