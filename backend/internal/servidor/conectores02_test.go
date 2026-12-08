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
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/conectores/tplink/probar", rol: "admin", cuerpo: map[string]any{"campos": map[string]any{"tplink.url": "http://192.0.2.7"}, "secretos": map[string]any{"TPLINK_CONTRASENA": "c"}}}, &p)
	if p.Ok || p.Error != msg || p.Textos["error"].Clave != "error.conector.prueba_tiempo" || !slices.Contains(b.re.pidio, "POST /conectores/tplink/probar") {
		t.Fatalf("%+v %v", p, b.re.pidio)
	}
	if w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/conectores/tplink/probar", rol: "admin", cuerpo: map[string]any{"campos": map[string]any{"tplink.url": 3}}}); w.Code != 400 {
		t.Fatal(w.Code)
	}
	b.re.err = firma.ErrSinServicio
	if w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/conectores/ipp/probar", rol: "admin", cuerpo: map[string]any{"campos": map[string]any{}}}); w.Code != 503 {
		t.Fatal(w.Code, w.Body)
	}
}

// Auditoría 0.2 #1: los secretos guardados solo van al destino guardado. Con otro destino, los obligatorios van en el cuerpo (si no,
// 400 sin abrir nada) y los opcionales que no vienen no se usan.
func TestProbarNoMandaSecretosAOtroDestino(t *testing.T) {
	b := nuevoBanco(t)
	b.re.heredados = map[string]map[string]any{}
	b.bien(pedido{metodo: "PUT", ruta: prefijo + "/conectores/tplink/bloque", rol: "admin", cuerpo: map[string]any{"campos": map[string]any{"tplink.url": "http://192.0.2.7"},
		"secretos": map[string]any{"TPLINK_USUARIO": "u", "TPLINK_CONTRASENA": "guardada"}}}, nil)
	b.re.pruebaConector = recolector.Prueba{OK: true, Leido: []recolector.Leido{}}
	probar := func(id string, cuerpo map[string]any) (int, string) {
		w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/conectores/" + id + "/probar", rol: "admin", cuerpo: cuerpo})
		return w.Code, w.Body.String()
	}
	for _, c := range []struct {
		id     string
		cuerpo map[string]any
	}{
		{"tplink", map[string]any{"campos": map[string]any{"tplink.url": "http://198.51.100.9"}}},
		{"tplink", map[string]any{"campos": map[string]any{}}}, // sin destino no es el guardado
		{"cisco-ios", map[string]any{"campos": map[string]any{"switch.host": "198.51.100.9"}}},
	} {
		if k, s := probar(c.id, c.cuerpo); k != 400 || !strings.Contains(s, "error.conector.otro_destino") {
			t.Fatal(c, k, s)
		}
	}
	if len(b.re.probados) != 0 {
		t.Fatal("no se abrió nada:", b.re.probados)
	}
	// Mismo destino: los guardados valen (no se mandan nulos).
	if k, s := probar("tplink", map[string]any{"campos": map[string]any{"tplink.url": "http://192.0.2.7"}}); k != 200 || len(b.re.probados) != 1 || b.re.probados[0]["secretos"] != nil && len(b.re.probados[0]["secretos"].(map[string]*string)) != 0 {
		t.Fatal(k, s, b.re.probados)
	}
	// Otro destino con la contraseña en el cuerpo: el usuario guardado (opcional) no viaja.
	if k, s := probar("tplink", map[string]any{"campos": map[string]any{"tplink.url": "http://198.51.100.9"}, "secretos": map[string]any{"TPLINK_CONTRASENA": "otra"}}); k != 200 {
		t.Fatal(k, s)
	}
	s := b.re.probados[1]["secretos"].(map[string]*string)
	if u, hay := s["TPLINK_USUARIO"]; !hay || u != nil || *s["TPLINK_CONTRASENA"] != "otra" {
		t.Fatal(s)
	}
}

// Auditoría 0.2 #5: lo que no pasa la validación al migrar no se pierde en silencio: queda en la bitácora como descartado y su rearme
// dice fallo (el recolector lo trata como sin bloque).
func TestMigracionAnotaLoDescartado(t *testing.T) {
	b := nuevoBanco(t)
	b.re.heredados = map[string]map[string]any{"cisco-ios": {"switch.host": "switch.lan"}, "ipp": {"impresora.ip": "192.0.2.6"}}
	var l []struct {
		Id     string
		Campos map[string]any
		Rearme struct {
			Estado string
			Error  *string
		}
	}
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/conectores/bloques", rol: "admin"}, &l)
	if len(l) != 2 || l[0].Id != "cisco-ios" || l[0].Rearme.Estado != "fallo" || l[0].Rearme.Error == nil || !strings.Contains(*l[0].Rearme.Error, "switch.host") || l[0].Campos["switch.host"] != "switch.lan" {
		t.Fatalf("%+v", l)
	}
	a, _ := b.bit.Pagina(ctx, 0, 50)
	j, _ := json.Marshal(a)
	if !strings.Contains(string(j), "descartados: cisco-ios") {
		t.Fatal(string(j))
	}
	// Ponerlo bien lo arregla.
	var x struct{ Rearme struct{ Estado string } }
	b.bien(pedido{metodo: "PUT", ruta: prefijo + "/conectores/cisco-ios/bloque", rol: "admin", cuerpo: map[string]any{"campos": map[string]any{"switch.host": "192.0.2.1"}}}, &x)
	if x.Rearme.Estado != "pendiente" {
		t.Fatal(x)
	}
}

// Auditoría 0.2 #9: sin estados a medias. Si conectores.json no se puede escribir, los secretos no se mandan.
func TestBloqueSinEstadosAMedias(t *testing.T) {
	b := nuevoBanco(t)
	b.re.heredados = map[string]map[string]any{}
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/conectores/bloques", rol: "admin"}, nil) // migra: el archivo ya existe
	os.Chmod(b.ajustes, 0o500)
	defer os.Chmod(b.ajustes, 0o750)
	w := b.pedir(pedido{metodo: "PUT", ruta: prefijo + "/conectores/tplink/bloque", rol: "admin", cuerpo: map[string]any{"campos": map[string]any{"tplink.url": "http://192.0.2.7"}, "secretos": map[string]any{"TPLINK_CONTRASENA": "c"}}})
	if w.Code/100 == 2 || len(b.re.secretos) != 0 {
		t.Fatal(w.Code, b.re.secretos)
	}
}

// Audit 0.3 N3: /ajustes/conectores gave the reader the connector's error as is (addresses, users); like /ajustes/fuentes, only the
// admin sees it whole.
func TestConectoresTapaElErrorAlLector(t *testing.T) {
	b := nuevoBanco(t)
	b.re.conectores = []recolector.EstadoConector{{ID: "bambu", Estado: "incompleto", Falta: []string{}, Error: "dial tcp 192.0.2.8:8883: usuario-raro rechazado"}}
	if s := b.pedir(pedido{metodo: "GET", ruta: prefijo + "/ajustes/conectores", rol: "admin"}).Body.String(); !strings.Contains(s, "192.0.2.8") {
		t.Fatalf("the admin sees it: %.300s", s)
	}
	w := b.pedir(pedido{metodo: "GET", ruta: prefijo + "/ajustes/conectores", rol: "lector"})
	if w.Code != 200 || strings.Contains(w.Body.String(), "192.0.2.8") || strings.Contains(w.Body.String(), "usuario-raro") {
		t.Fatalf("%d %.2000s", w.Code, w.Body)
	}
}
