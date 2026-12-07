package servidor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/wsd"
)

// Instalación nueva, sin importar: no hay prefijo en el inventario, y la red de la casa es la subred que reporta el descubridor. Un
// prefijo importado sigue mandando.
func TestRedDeLaCasaSinImportar(t *testing.T) {
	b := nuevoBanco(t)
	ahora := time.Now().UTC()
	b.re.wsd = wsd.Resultado{Preguntado: ahora, Camaras: []wsd.Camara{{IP: "192.0.2.40", Puerto: 80, Visto: ahora}, {IP: "198.51.100.5", Puerto: 80, Visto: ahora}}}
	descubiertas := func() string {
		t.Helper()
		w := b.pedir(pedido{metodo: "GET", ruta: prefijo + "/camaras/descubiertas", rol: "admin"})
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
		return w.Body.String()
	}
	probar := func(ip string) bool { // ¿se rechaza por estar fuera de la casa?
		t.Helper()
		w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/camaras/probar", rol: "admin", cuerpo: map[string]any{"ip": ip, "tipo": "onvif", "usuario": "lector", "contrasena": "secreto-camara-prueba"}})
		return strings.Contains(w.Body.String(), "error.camara.ip_fuera")
	}
	if s := descubiertas(); strings.Contains(s, "192.0.2.40") {
		t.Fatal("sin red conocida, ninguna:", s)
	}
	b.lote(lectura.Observados, lectura.DatosObservados{Red: "192.0.2.0/24", Equipos: []lectura.Observado{}}, 0)
	if s := descubiertas(); !strings.Contains(s, "192.0.2.40") || strings.Contains(s, "198.51.100.5") {
		t.Fatal("las de la subred del descubridor, y solo esas:", s)
	}
	if !probar("198.51.100.5") || probar("192.0.2.40") {
		t.Fatal("se prueba lo de la subred y solo eso")
	}
	for _, mala := range []string{"0.0.0.0/0", "basura", ""} { // una que no sirve no borra la buena
		b.lote(lectura.Observados, lectura.DatosObservados{Red: mala, Equipos: []lectura.Observado{}}, 0)
	}
	if s := descubiertas(); !strings.Contains(s, "192.0.2.40") {
		t.Fatal("se quedó la última buena:", s)
	}
	b.llenar() // importa la red: manda la del inventario
	b.lote(lectura.Observados, lectura.DatosObservados{Red: "198.51.100.0/24", Equipos: []lectura.Observado{}}, 0)
	if s := descubiertas(); !strings.Contains(s, "192.0.2.40") || strings.Contains(s, "198.51.100.5") {
		t.Fatal("el prefijo importado manda:", s)
	}
}

// De 0.1 a 0.2: ajustes.json estaba en datos; si en la carpeta de ajustes no hay, se copia (0640, el recolector lo lee por grupo), se
// anota en la bitácora y el viejo se queda. Una sola vez.
func TestAjustesDe01PasanASuCarpeta(t *testing.T) {
	b := nuevoBanco(t)
	viejo, nuevo := filepath.Join(b.datos, ArchivoAjustes), filepath.Join(b.ajustes, ArchivoAjustes)
	os.WriteFile(viejo, []byte(`{"idioma":"en","velocidad":false}`), 0o600)
	if err := b.s.MoverAjustes(ctx); err != nil {
		t.Fatal(err)
	}
	d, err := os.ReadFile(nuevo)
	i, _ := os.Stat(nuevo)
	if err != nil || string(d) != `{"idioma":"en","velocidad":false}` || i.Mode().Perm() != 0o640 {
		t.Fatal(string(d), err, i)
	}
	if _, err := os.Stat(viejo); err != nil {
		t.Fatal("el viejo se queda")
	}
	os.WriteFile(viejo, []byte(`{"idioma":"es"}`), 0o600)
	if err := b.s.MoverAjustes(ctx); err != nil {
		t.Fatal(err)
	}
	if d, _ := os.ReadFile(nuevo); string(d) != `{"idioma":"en","velocidad":false}` {
		t.Fatal("con ajustes en su carpeta, no se toca:", string(d))
	}
	a, _ := b.bit.Pagina(ctx, 0, 50)
	n := 0
	for _, x := range a {
		if x.Que == "ajustes movidos" {
			n++
		}
	}
	if n != 1 {
		t.Fatal("un asiento:", n)
	}
}
