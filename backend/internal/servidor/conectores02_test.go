package servidor

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/conector"
	"tonatiuh/backend/internal/firma"
	"tonatiuh/backend/internal/recolector"
)

// 0.2, agregar aparato: qué pide cada conector de lectura.
func TestTiposDeConector(t *testing.T) {
	b := nuevoBanco(t)
	if w := b.pedir(pedido{metodo: "GET", ruta: prefijo + "/conectores/tipos", rol: "lector"}); w.Code != 403 {
		t.Fatal(w.Code)
	}
	var l []struct {
		Id                       string
		DeFabrica, SaleAInternet bool
		Campos                   []struct {
			Nombre, Tipo, Etiqueta string
			Opcional               bool
			Textos                 map[string]struct{ Clave string }
		}
		Secretos []struct {
			Nombre   string
			Opcional bool
			Textos   map[string]struct{ Clave string }
		}
	}
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/conectores/tipos", rol: "admin"}, &l)
	por := map[string]int{}
	for i, x := range l {
		por[x.Id] = i
	}
	tp := l[por["tplink"]]
	if len(tp.Campos) != 2 || tp.Campos[0].Nombre != "tplink.url" || tp.Campos[0].Tipo != "url" || tp.Campos[0].Opcional || tp.Campos[0].Textos["etiqueta"].Clave != "conector.campo.tplink_url" || !strings.HasPrefix(tp.Campos[0].Etiqueta, "URL de la página del TP-Link") {
		t.Fatalf("%+v", tp)
	}
	if len(tp.Secretos) != 2 || tp.Secretos[0].Nombre != "TPLINK_USUARIO" || !tp.Secretos[0].Opcional || tp.Secretos[1].Textos["etiqueta"].Clave != "conector.secreto.tplink_contrasena" {
		t.Fatalf("%+v", tp.Secretos)
	}
	if v := l[por["velocidad"]]; !v.DeFabrica || !v.SaleAInternet || l[por["tplink"]].DeFabrica {
		t.Fatalf("%+v", v)
	}
	for _, c := range l[por["tapo"]].Campos {
		if c.Nombre == "go2rtc" {
			t.Fatal("go2rtc lo pone el instalador")
		}
	}
}

// Los bloques: la primera vez se migran los de recolector.json; luego, poner, quitar y el rearme. Ningún secreto se guarda en el
// núcleo ni sale en la bitácora.
func TestBloquesDeConector(t *testing.T) {
	b := nuevoBanco(t)
	b.re.heredados = map[string]map[string]any{"ipp": {"impresora.ip": "192.0.2.6"}, "pc": {"computadora.broker": "192.0.2.5:1883"}, "agente": {"computadora.broker": "192.0.2.5:1883"}}
	b.re.puestos = map[string]bool{"MQTT_USUARIO": true, "MQTT_CONTRASENA": true}
	var l []struct {
		Id       string
		Campos   map[string]any
		Secretos map[string]bool
		Quien    string
		Rearme   struct{ Estado string }
	}
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/conectores/bloques", rol: "admin"}, &l)
	if len(l) != 3 || l[0].Id != "ipp" || l[0].Campos["impresora.ip"] != "192.0.2.6" || l[0].Quien != "migración" || l[0].Rearme.Estado != "pendiente" || !l[1].Secretos["MQTT_USUARIO"] {
		t.Fatalf("%+v", l)
	}
	archivo := filepath.Join(b.ajustes, conector.ArchivoBloques)
	if i, err := os.Stat(archivo); err != nil || i.Mode().Perm() != 0o640 {
		t.Fatal(i, err)
	}
	b.re.heredados = map[string]map[string]any{"tplink": {"tplink.url": "http://192.0.2.99"}}
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/conectores/bloques", rol: "admin"}, &l)
	if len(l) != 3 {
		t.Fatal("se migra una sola vez", l)
	}

	var x struct {
		Id       string
		Secretos map[string]bool
		Cambiado time.Time
		Rearme   struct{ Estado string }
	}
	b.bien(pedido{metodo: "PUT", ruta: prefijo + "/conectores/tplink/bloque", rol: "admin", cuerpo: map[string]any{"campos": map[string]any{"tplink.url": "http://192.0.2.7"},
		"secretos": map[string]any{"TPLINK_CONTRASENA": "muy-secreta"}}}, &x)
	if x.Id != "tplink" || !x.Secretos["TPLINK_CONTRASENA"] || x.Secretos["TPLINK_USUARIO"] || x.Rearme.Estado != "pendiente" {
		t.Fatalf("%+v", x)
	}
	if len(b.re.secretos) != 1 || *b.re.secretos[0]["TPLINK_CONTRASENA"] != "muy-secreta" {
		t.Fatal(b.re.secretos)
	}
	d, _ := os.ReadFile(archivo)
	a, _ := b.bit.Pagina(ctx, 0, 50)
	j, _ := json.Marshal(a)
	if strings.Contains(string(d), "muy-secreta") || strings.Contains(string(j), "muy-secreta") || !strings.Contains(string(j), "TPLINK_CONTRASENA") || !strings.Contains(string(j), "conectores migrados") {
		t.Fatal(string(d), string(j))
	}
	// El recolector ya lo armó con este bloque: al día.
	cambiado := x.Cambiado
	b.re.conectores = []recolector.EstadoConector{{ID: "tplink", Estado: "corre", Falta: []string{}, Bloque: &cambiado, Armado: &cambiado}}
	var cs []struct {
		Id     string
		Rearme struct {
			Estado string
			Armado *time.Time
		}
	}
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/ajustes/conectores", rol: "admin"}, &cs)
	for _, c := range cs {
		if c.Id == "tplink" && (c.Rearme.Estado != "al_dia" || c.Rearme.Armado == nil) || c.Id == "ipp" && c.Rearme.Estado != "pendiente" || c.Id == "host" && c.Rearme.Estado != "pendiente" {
			t.Fatalf("%+v", c)
		}
	}

	for _, c := range []struct {
		ruta   string
		cuerpo map[string]any
		codigo int
		clave  string
	}{
		{"tplink", map[string]any{"campos": map[string]any{"tplink.url": "ftp://x"}}, 400, "error.conector.campo"},
		{"tplink", map[string]any{"campos": map[string]any{"go2rtc": "unix:/x"}}, 400, "error.conector.de_mas"},
		{"tplink", map[string]any{"campos": map[string]any{}, "secretos": map[string]any{"SW_AUTH": "x"}}, 400, "error.conector.de_mas"},
		{"github", map[string]any{"campos": map[string]any{}}, 404, "error.conector.no_existe"},
	} {
		w := b.pedir(pedido{metodo: "PUT", ruta: prefijo + "/conectores/" + c.ruta + "/bloque", rol: "admin", cuerpo: c.cuerpo})
		if w.Code != c.codigo || !strings.Contains(w.Body.String(), c.clave) {
			t.Error(c.ruta, c.cuerpo, w.Code, w.Body)
		}
	}
	if w := b.pedir(pedido{metodo: "PUT", ruta: prefijo + "/conectores/tplink/bloque", rol: "lector", cuerpo: map[string]any{"campos": map[string]any{}}}); w.Code != 403 {
		t.Fatal(w.Code)
	}

	// Quitar pc: sus secretos MQTT siguen, porque agente (con bloque) los usa; los de tplink se quitan con él.
	b.re.secretos = nil
	if w := b.pedir(pedido{metodo: "DELETE", ruta: prefijo + "/conectores/pc/bloque", rol: "admin"}); w.Code != 204 || len(b.re.secretos) != 0 {
		t.Fatal(w.Code, b.re.secretos)
	}
	if w := b.pedir(pedido{metodo: "DELETE", ruta: prefijo + "/conectores/tplink/bloque", rol: "admin"}); w.Code != 204 || len(b.re.secretos) != 1 {
		t.Fatal(w.Code, b.re.secretos)
	}
	if s := b.re.secretos[0]; len(s) != 2 || s["TPLINK_USUARIO"] != nil || s["TPLINK_CONTRASENA"] != nil {
		t.Fatal(s)
	}
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/conectores/bloques", rol: "admin"}, &l)
	if slices.ContainsFunc(l, func(x struct {
		Id       string
		Campos   map[string]any
		Secretos map[string]bool
		Quien    string
		Rearme   struct{ Estado string }
	}) bool {
		return x.Id == "tplink" || x.Id == "pc"
	}) {
		t.Fatal(l)
	}
	// Sin recolector, un secreto no se puede guardar: 409 y el bloque no cambia.
	b.re.err = firma.ErrSinServicio
	w := b.pedir(pedido{metodo: "PUT", ruta: prefijo + "/conectores/bambu/bloque", rol: "admin", cuerpo: map[string]any{"campos": map[string]any{"bambu.servidor": "https://192.0.2.8"}, "secretos": map[string]any{"BAMBU_TOKEN": "t"}}})
	if w.Code != 409 || strings.Contains(mustRead(archivo), "bambu") {
		t.Fatal(w.Code, w.Body)
	}
}

func mustRead(r string) string { d, _ := os.ReadFile(r); return string(d) }

// Probar: el recolector lee una vez; pasado el tope lo dice con su texto; una a la vez la cuida el recolector (429).
func TestProbarConector(t *testing.T) {
	b := nuevoBanco(t)
	msg := "La prueba tardó más de 30 s"
	b.re.pruebaConector = recolector.Prueba{Error: &msg, Tiempo: true, Leido: []recolector.Leido{}}
	var p struct {
		Ok     bool
		Error  string
		Textos map[string]struct{ Clave string }
	}
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/conectores/tplink/probar", rol: "admin", cuerpo: map[string]any{"campos": map[string]any{"tplink.url": "http://192.0.2.7"}}}, &p)
	if p.Ok || p.Error != msg || p.Textos["error"].Clave != "error.conector.prueba_tiempo" || !slices.Contains(b.re.pidio, "POST /conectores/tplink/probar") {
		t.Fatalf("%+v %v", p, b.re.pidio)
	}
	if w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/conectores/tplink/probar", rol: "admin", cuerpo: map[string]any{"campos": map[string]any{"tplink.url": 3}}}); w.Code != 400 {
		t.Fatal(w.Code)
	}
	b.re.err = firma.ErrSinServicio
	if w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/conectores/tplink/probar", rol: "admin", cuerpo: map[string]any{"campos": map[string]any{}}}); w.Code != 503 {
		t.Fatal(w.Code, w.Body)
	}
}
