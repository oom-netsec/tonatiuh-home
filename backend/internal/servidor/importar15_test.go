package servidor

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/versiones"
)

// exportar como admin: el archivo tal cual.
func (b *banco) exportar() (crudo []byte, m map[string]any) {
	b.t.Helper()
	w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/ajustes/exportar", rol: "admin"})
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Disposition"), `attachment; filename="tonatiuh-`) {
		b.t.Fatalf("%d %v %s", w.Code, w.Header(), w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		b.t.Fatal(err)
	}
	return w.Body.Bytes(), m
}

func (b *banco) simular(archivo any, conProgramadas bool) (r api.SimulacroImportacion) {
	b.t.Helper()
	ruta := "/api/v1/ajustes/importar/simulacro"
	if conProgramadas {
		ruta += "?programadas=true"
	}
	b.bien(pedido{metodo: "POST", ruta: ruta, rol: "admin", cuerpo: archivo}, &r)
	return r
}

func (b *banco) importar(archivo any, huella string, conProgramadas bool) (int, string) {
	b.t.Helper()
	w := b.pedir(b.conPIN("POST", "/ajustes/importar", map[string]any{"huella": huella, "archivo": archivo, "programadas": conProgramadas}))
	return w.Code, w.Body.String()
}

func cambios(l []api.CambioImportado) (r []string) {
	for _, c := range l {
		r = append(r, string(c.Objeto)+" "+c.Nombre)
	}
	return r
}

func datosArchivo(m map[string]any) map[string]any { return m["datos"].(map[string]any) }

func sinEquipo(m map[string]any, nombre string) {
	d := datosArchivo(m)
	d["equipos"] = slices.DeleteFunc(d["equipos"].([]any), func(e any) bool { return e.(map[string]any)["nombre"] == nombre })
}

func equipoEn(m map[string]any, nombre string) map[string]any {
	for _, e := range datosArchivo(m)["equipos"].([]any) {
		if e.(map[string]any)["nombre"] == nombre {
			return e.(map[string]any)
		}
	}
	return nil
}

func TestExportarEImportar(t *testing.T) {
	b := nuevoBanco(t)
	ids := b.llenar()
	if err := b.s.Silencios.Poner(ctx, "switch", "ntp", "h1", "No hay NTP", "admin", "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
	var p api.Programada
	b.bien(b.conPIN("POST", "/programadas", map[string]any{"accion": "bounce", "puerto": "Gi0/9", "cuando": map[string]any{"tipo": "semanal", "hora": "04:00", "dias": []string{"lunes"}}, "confirmado": true}), &p)

	if w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/ajustes/exportar", rol: "lector"}); w.Code != 403 {
		t.Fatal("solo admin", w.Code)
	}
	crudo, m := b.exportar()
	if strings.Contains(string(crudo), clave) || strings.Contains(string(crudo), "$argon") || strings.Contains(string(crudo), pin) {
		t.Fatal("se fue un secreto")
	}
	d := datosArchivo(m)
	if len(d["equipos"].([]any)) != len(b.s.Inventario.Foto().Equipos) || len(d["programadas"].([]any)) != 1 || len(d["silencios"].([]any)) != 1 || len(d["pisos"].([]any)) != 1 {
		t.Fatalf("%v", d)
	}
	if c := d["pisos"].([]any)[0].(map[string]any)["cuartos"].([]any)[0].(map[string]any); c["color"] != "#dbeafe" {
		t.Fatalf("el piso va completo: %v", c)
	}
	var n int
	if err := b.op.Lee().QueryRowContext(ctx, "SELECT COUNT(*) FROM asientos WHERE que = 'exportar' AND quien = 'admin'").Scan(&n); err != nil || n != 1 {
		t.Fatal("sin asiento", n, err)
	}

	s := b.simular(m, false)
	if len(s.Agrega)+len(s.Cambia)+len(s.Quita)+len(s.Conflictos) > 0 || s.ConProgramadas || s.Programadas != 1 || len(s.Avisos) != 1 || s.Desde.Quien != "admin" || s.Desde.Formato != 1 {
		t.Fatalf("lo mismo no cambia nada: %+v", s)
	}

	equipoEn(m, "DVR")["nombre"] = "DVR bis"
	sinEquipo(m, "HP")
	d["silencios"], d["programadas"] = []any{}, []any{} // sin la bandera, la programada de aquí se queda
	s = b.simular(m, false)
	if !slices.Equal(cambios(s.Cambia), []string{"equipo DVR bis"}) || !slices.Equal(s.Cambia[0].Campos, []string{"nombre"}) ||
		!slices.Equal(cambios(s.Quita), []string{"equipo HP", "silencio ntp · switch"}) || s.Programadas != 0 {
		t.Fatalf("%+v", s)
	}
	if k, r := b.importar(m, strings.Repeat("0", 64), false); k != 409 || !strings.Contains(r, "error.importar.cambio") {
		t.Fatal("otra huella", k, r)
	}
	if k, r := b.importar(m, s.Huella, true); k != 409 || !strings.Contains(r, "error.importar.cambio") {
		t.Fatal("otra bandera", k, r)
	}
	sinPIN := b.conPIN("POST", "/ajustes/importar", map[string]any{"huella": s.Huella, "archivo": m})
	sinPIN.cab = nil
	if w := b.pedir(sinPIN); w.Code != 401 {
		t.Fatal("sin PIN", w.Code)
	}
	k, r := b.importar(m, s.Huella, false)
	var hecha api.ImportacionHecha
	if k != 200 || json.Unmarshal([]byte(r), &hecha) != nil || hecha.Cambiados != 1 || hecha.Quitados != 2 || hecha.Agregados != 0 || hecha.Programadas != 0 {
		t.Fatal(k, r)
	}
	f := b.s.Inventario.Foto()
	if f.Equipo(ids["DVR"]).Nombre != "DVR bis" || f.Equipo(ids["HP"]).Etapa != inventario.Retirado || len(f.Equipos) != 8 {
		t.Fatal("no se aplicó")
	}
	if l, _ := b.s.Agenda.Lista(ctx); len(l) != 1 || !l[0].Activa {
		t.Fatal("la programada de aquí no se toca sin la bandera", l)
	}
	if l, _ := b.s.Silencios.De(ctx, "switch"); len(l) != 0 {
		t.Fatal("el silencio se quita", l)
	}
	if err := b.op.Lee().QueryRowContext(ctx, "SELECT COUNT(*) FROM asientos WHERE que = 'importar' AND quien = 'admin'").Scan(&n); err != nil || n != 1 {
		t.Fatal("sin asiento", n, err)
	}
	if k, _ := b.importar(m, s.Huella, false); k != 409 {
		t.Fatal("la misma huella ya no vale: lo guardado cambió", k)
	}

	// el de antes lo deja como estaba
	viejo, err := os.ReadFile(filepath.Join(b.datos, "importaciones", hecha.Antes))
	if err != nil {
		t.Fatal(err)
	}
	var antes map[string]any
	if err := json.Unmarshal(viejo, &antes); err != nil {
		t.Fatal(err)
	}
	s = b.simular(antes, false)
	if k, r := b.importar(antes, s.Huella, false); k != 200 {
		t.Fatal(k, r)
	}
	f = b.s.Inventario.Foto()
	if f.Equipo(ids["DVR"]).Nombre != "DVR" || f.Equipo(ids["HP"]).Etapa != inventario.EnUso {
		t.Fatal("no regresó")
	}
	if l, _ := b.s.Silencios.De(ctx, "switch"); l["ntp"].Motivo != "No hay NTP" || l["ntp"].Huella != "h1" {
		t.Fatal("el silencio regresa con su huella", l)
	}
	if s := b.simular(antes, false); len(s.Agrega)+len(s.Cambia)+len(s.Quita) > 0 {
		t.Fatalf("ya quedó igual: %+v", s)
	}
}

func TestImportarProgramadas(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	var p api.Programada
	b.bien(b.conPIN("POST", "/programadas", map[string]any{"accion": "bounce", "puerto": "Gi0/9", "cuando": map[string]any{"tipo": "semanal", "hora": "04:00", "dias": []string{"lunes"}}, "confirmado": true}), &p)
	_, m := b.exportar()
	otra := map[string]any{}
	for k, v := range datosArchivo(m)["programadas"].([]any)[0].(map[string]any) {
		otra[k] = v
	}
	otra["id"], otra["accion"] = "0197a000-0000-7000-8000-0000000000f1", "apagar"
	datosArchivo(m)["programadas"] = []any{otra}

	s := b.simular(m, false)
	if len(s.Agrega)+len(s.Quita) > 0 || s.Programadas != 1 || s.ConProgramadas {
		t.Fatalf("sin bandera no se tocan: %+v", s)
	}
	s = b.simular(m, true)
	if !s.ConProgramadas || !slices.Equal(cambios(s.Agrega), []string{"programada apagar Gi0/9"}) || !slices.Equal(cambios(s.Quita), []string{"programada bounce Gi0/9"}) || len(s.Avisos) != 0 {
		t.Fatalf("%+v", s)
	}
	if k, r := b.importar(m, s.Huella, false); k != 409 {
		t.Fatal("la bandera va en la huella", k, r)
	}
	b.ej.pidio = nil
	k, r := b.importar(m, s.Huella, true)
	var hecha api.ImportacionHecha
	if k != 200 || json.Unmarshal([]byte(r), &hecha) != nil || hecha.Programadas != 2 || hecha.Agregados != 1 || hecha.Quitados != 1 {
		t.Fatal(k, r)
	}
	if !slices.Contains(b.ej.pidio, "DELETE /permisos/"+p.Id.String()) || !slices.ContainsFunc(b.ej.permisos, func(x ordenes.Permiso) bool { return x.ID == otra["id"] && x.Quien == "admin" }) {
		t.Fatal("permisos", b.ej.pidio)
	}
	l, _ := b.s.Agenda.Lista(ctx)
	estado := map[string]bool{}
	for _, x := range l {
		estado[x.ID] = x.Activa
	}
	if len(l) != 2 || estado[p.Id.String()] || !estado[otra["id"].(string)] {
		t.Fatal(l)
	}

	// con el switch que no existe aquí, conflicto
	_, m = b.exportar()
	datosArchivo(m)["programadas"].([]any)[0].(map[string]any)["switch"] = "sotano"
	if s := b.simular(m, true); len(s.Conflictos) != 1 || s.Conflictos[0].Textos == nil {
		t.Fatalf("%+v", s)
	}
}

func TestImportarArchivosMalos(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	ruta := "/api/v1/ajustes/importar/simulacro"
	for nombre, c := range map[string]struct {
		cuerpo any
		k      int
		clave  string
	}{
		"más nueva":    {map[string]any{"formato": 2, "tonatiuh": map[string]any{"version": "2030.01.01-0123456789"}}, 409, "error.importar.mas_nueva"},
		"sin datos":    {map[string]any{"formato": 1}, 400, "error.importar.formato"},
		"muy grande":   {`{"formato":1,"x":"` + strings.Repeat("a", 9<<20) + `"}`, 400, "error.importar.grande"},
		"no es objeto": {`[]`, 400, ""},
	} {
		w := b.pedir(pedido{metodo: "POST", ruta: ruta, rol: "admin", cuerpo: c.cuerpo})
		if w.Code != c.k || !strings.Contains(w.Body.String(), c.clave) {
			t.Errorf("%s: %d %.300s", nombre, w.Code, w.Body)
		}
	}
	// ids que no son canónicos (B7): ni de equipos ni de programadas
	_, m := b.exportar()
	e := datosArchivo(m)["equipos"].([]any)[0].(map[string]any)
	e["id"] = strings.ToUpper(e["id"].(string))
	if w := b.pedir(pedido{metodo: "POST", ruta: ruta, rol: "admin", cuerpo: m}); w.Code != 400 {
		t.Errorf("id de equipo en mayúsculas: %d %.300s", w.Code, w.Body)
	}
	defer func(t int) { topeArchivo = t }(topeArchivo)
	topeArchivo = 1000
	w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/ajustes/exportar", rol: "admin"})
	if w.Code != 409 || !strings.Contains(w.Body.String(), "error.exportar.grande") {
		t.Fatal(w.Code, w.Body)
	}
}

func TestImportacionesSeGuardanDiez(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	dir := filepath.Join(b.datos, "importaciones")
	os.MkdirAll(dir, 0o700)
	for i := range 12 {
		os.WriteFile(filepath.Join(dir, "antes-2026-01-"+string(rune('a'+i))+".json"), []byte("{}"), 0o600)
	}
	_, m := b.exportar()
	equipoEn(m, "DVR")["notas"] = "otra"
	s := b.simular(m, false)
	k, r := b.importar(m, s.Huella, false)
	var hecha api.ImportacionHecha
	if k != 200 || json.Unmarshal([]byte(r), &hecha) != nil {
		t.Fatal(k, r)
	}
	l, _ := filepath.Glob(filepath.Join(dir, "antes-*.json"))
	if len(l) != 10 || !slices.Contains(l, filepath.Join(dir, hecha.Antes)) || slices.Contains(l, filepath.Join(dir, "antes-2026-01-a.json")) {
		t.Fatal(l)
	}
}

func TestAcercaDisponible(t *testing.T) {
	b := nuevoBanco(t)
	desde := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	b.s.Desde = desde
	var a api.Acerca
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/ajustes/acerca", rol: "lector"}, &a)
	if a.Disponible != nil || a.Desde == nil || !a.Desde.Equal(desde) {
		t.Fatalf("%+v", a)
	}
	os.MkdirAll(filepath.Join(b.datos, "avisos"), 0o700)
	escribir := func(version, preparada string) {
		j, _ := json.Marshal(map[string]any{"version": version, "commit": "0f2a87d", "contrato": "1.15.0", "preparada": preparada, "cambios": []string{"Exportar"}, "pasos": []string{}})
		os.WriteFile(filepath.Join(b.datos, "avisos", "disponible.json"), j, 0o644)
	}
	for _, c := range []struct {
		version, preparada string
		hay, nueva         bool
	}{
		{"2026.12.03-0f2a87d237", "2026-12-03T09:00:00Z", true, true},
		{"2026.12.03-0f2a87d237-ensayo", "2026-12-01T09:00:00Z", true, false}, // preparada antes de que esta arrancara
		{"prueba", "2026-12-03T09:00:00Z", false, false},                      // no tiene la forma
		{"2026.12.03-0f2a87d237", "ayer", false, false},
	} {
		escribir(c.version, c.preparada)
		var a api.Acerca
		b.bien(pedido{metodo: "GET", ruta: "/api/v1/ajustes/acerca", rol: "lector"}, &a)
		if (a.Disponible != nil) != c.hay || a.Disponible != nil && (a.Disponible.Nueva != c.nueva || a.Disponible.Version != c.version) {
			t.Errorf("%+v: %+v", c, a.Disponible)
		}
	}
}

func TestArranco(t *testing.T) {
	b := nuevoBanco(t)
	t1 := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	d, err := Arranco(ctx, b.op, "v1", t1)
	if err != nil || !d.Equal(t1) {
		t.Fatal(d, err)
	}
	if d, _ := Arranco(ctx, b.op, "v1", t1.Add(time.Hour)); !d.Equal(t1) {
		t.Fatal("la misma versión no cambia su desde", d)
	}
	if d, _ := Arranco(ctx, b.op, "v2", t1.Add(time.Hour)); !d.Equal(t1.Add(time.Hour)) {
		t.Fatal("otra versión empieza su desde", d)
	}
}

// 1.15.1: la clave de desde no cae en el prefijo de versiones, y la fila vieja se muda sin perder la fecha.
func TestArrancoNoEnsuciaVersiones(t *testing.T) {
	b := nuevoBanco(t)
	t1 := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	if err := b.op.Tx(ctx, func(tx base.Consultor) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO ajustes VALUES ('version desde', ?)", `{"version":"v1","desde":"2026-12-02T10:00:00Z"}`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if d, err := Arranco(ctx, b.op, "v1", t1.Add(time.Hour)); err != nil || !d.Equal(t1) {
		t.Fatal("la fecha de la fila vieja se pierde", d, err)
	}
	var log bytes.Buffer
	if _, err := versiones.Nuevo(ctx, b.op, time.Now, slog.New(slog.NewTextHandler(&log, nil))); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(log.String(), "ERROR") {
		t.Fatal("versiones lee desde como equipo:", log.String())
	}
}

func TestImportarConservaEtapaPrevia(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	m := mac(60)
	if err := b.s.Inventario.Aprobar(ctx, inventario.Actor{Quien: "admin", Desde: "127.0.0.1"}, []string{m}, func(string) (inventario.Visto, bool) { return inventario.Visto{}, true }); err != nil {
		t.Fatal(err)
	}
	id := b.s.Inventario.Foto().DeMAC(m).ID
	b.bien(b.conPIN("POST", "/equipos/"+id+"/retiro", nil), nil)
	_, x := b.exportar()
	s := b.simular(x, false)
	if len(s.Agrega)+len(s.Cambia)+len(s.Quita) > 0 {
		t.Fatalf("nada cambió: %+v", s)
	}
	if k, r := b.importar(x, s.Huella, false); k != 200 {
		t.Fatal(k, r)
	}
	var e api.Equipo
	b.bien(b.conPIN("DELETE", "/equipos/"+id+"/retiro", nil), &e)
	if e.Etapa != "aprobado" {
		t.Fatalf("regresó a %s", e.Etapa)
	}
}

func TestImportarProgramadasValidaComoProgramar(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	b.bien(b.conPIN("POST", "/programadas", map[string]any{"accion": "bounce", "puerto": "Gi0/9", "cuando": map[string]any{"tipo": "semanal", "hora": "04:00", "dias": []string{"lunes"}}, "confirmado": true}), nil)
	_, m := b.exportar()
	base := datosArchivo(m)["programadas"].([]any)[0].(map[string]any)
	otra := func(id string, cambia func(map[string]any)) map[string]any {
		x := map[string]any{}
		for k, v := range base {
			x[k] = v
		}
		x["id"] = id
		cambia(x)
		return x
	}
	datosArchivo(m)["programadas"] = []any{
		otra("0197a000-0000-7000-8000-0000000000f2", func(x map[string]any) { x["puerto"] = "Gi0/77" }),
		otra("0197a000-0000-7000-8000-0000000000f3", func(x map[string]any) { x["cuando"] = map[string]any{"tipo": "una", "hora": "04:00"} }),
		otra("0197a000-0000-7000-8000-0000000000f4", func(x map[string]any) { x["accion"] = "poe_apagar" }), // Gi0/9 no tiene PoE
	}
	s := b.simular(m, true)
	claves := []string{}
	for _, c := range s.Conflictos {
		if c.Textos == nil {
			t.Fatalf("%+v", c)
		}
		claves = append(claves, (*c.Textos)["mensaje"].Clave)
	}
	slices.Sort(claves)
	if !slices.Equal(claves, []string{"error.accion.puerto_inexistente", "error.accion.sin_poe", "error.programada.cuando"}) {
		t.Fatalf("%v %+v", claves, s.Conflictos)
	}
}

func TestPodarNoBorraElNuevo(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	dir := filepath.Join(b.datos, "importaciones")
	os.MkdirAll(dir, 0o700)
	for i := range 12 { // el servidor no tiene reloj propio: los de antes pueden parecer del futuro
		os.WriteFile(filepath.Join(dir, "antes-2099-01-"+string(rune('a'+i))+".json"), []byte("{}"), 0o600)
	}
	_, m := b.exportar()
	equipoEn(m, "DVR")["notas"] = "otra"
	s := b.simular(m, false)
	k, r := b.importar(m, s.Huella, false)
	var hecha api.ImportacionHecha
	if k != 200 || json.Unmarshal([]byte(r), &hecha) != nil {
		t.Fatal(k, r)
	}
	l, _ := filepath.Glob(filepath.Join(dir, "antes-*.json"))
	if len(l) != 10 || !slices.Contains(l, filepath.Join(dir, hecha.Antes)) {
		t.Fatal(hecha.Antes, l)
	}
}

func TestAntesGrandeSeAvisa(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	_, m := b.exportar()
	d := datosArchivo(m)
	d["equipos"], d["enlaces"], d["programadas"], d["silencios"] = []any{}, []any{}, []any{}, []any{}
	d["diagrama"].(map[string]any)["nodos"] = []any{}
	chico, _ := json.Marshal(m)
	defer func(t int) { topeArchivo = t }(topeArchivo)
	topeArchivo = len(chico) + 100 // el archivo cabe; lo de antes, con todos los equipos, no
	s := b.simular(m, false)
	k, r := b.importar(m, s.Huella, false)
	var hecha api.ImportacionHecha
	if k != 200 || json.Unmarshal([]byte(r), &hecha) != nil || hecha.Avisos == nil || len(*hecha.Avisos) != 1 || (*(*hecha.Avisos)[0].Textos)["mensaje"].Clave != "importar.aviso.antes_grande" {
		t.Fatal(k, r)
	}
	if _, err := os.Stat(filepath.Join(b.datos, "importaciones", hecha.Antes)); err != nil {
		t.Fatal("se guarda igual", err)
	}
}

func TestImportarSilencios(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	_, m := b.exportar()
	silencio := func(equipo, hallazgo string) map[string]any {
		return map[string]any{"equipo": equipo, "hallazgo": hallazgo, "motivo": "No hay NTP", "quien": "otro", "desde": "2020-01-01T00:00:00Z", "huella": "h1"}
	}
	datosArchivo(m)["silencios"] = []any{silencio("switch", "a b")}
	if w := b.pedir(pedido{metodo: "POST", ruta: "/api/v1/ajustes/importar/simulacro", rol: "admin", cuerpo: m}); w.Code != 400 {
		t.Fatal("hallazgo con espacio", w.Code)
	}
	datosArchivo(m)["silencios"] = []any{silencio("nadie", "ntp")}
	if s := b.simular(m, false); len(s.Conflictos) != 1 || (*s.Conflictos[0].Textos)["mensaje"].Clave != "importar.conflicto.equipo" {
		t.Fatalf("%+v", s.Conflictos)
	}
	datosArchivo(m)["silencios"] = []any{silencio("switch", "ntp")}
	s := b.simular(m, false)
	if k, r := b.importar(m, s.Huella, false); k != 200 {
		t.Fatal(k, r)
	}
	l, _ := b.s.Silencios.De(ctx, "switch")
	if x := l["ntp"]; x.Quien != "admin" || x.Cuando.Year() == 2020 || x.Motivo != "No hay NTP" {
		t.Fatalf("entra a nombre de quien importa: %+v", x)
	}
}

// B8: una programada importada con aviso entra por confirmar, sin permiso del ejecutor; el simulacro enseña qué hará y su
// aviso. El dueño la confirma con PIN, con su 428 de siempre.
func TestImportarProgramadaConAviso(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	b.ej.mu.Lock()
	b.ej.avisos = map[string]string{"Gi0/5": "Se cae el AP de la sala"}
	b.ej.mu.Unlock()
	b.s.Acciones.Refrescar()
	b.bien(b.conPIN("POST", "/programadas", map[string]any{"accion": "bounce", "puerto": "Gi0/9", "cuando": map[string]any{"tipo": "semanal", "hora": "04:00", "dias": []string{"lunes"}}, "confirmado": true}), nil)
	_, m := b.exportar()
	base := datosArchivo(m)["programadas"].([]any)[0].(map[string]any)
	otra := func(id, puerto string) map[string]any {
		x := map[string]any{}
		for k, v := range base {
			x[k] = v
		}
		x["id"], x["puerto"] = id, puerto
		return x
	}
	const conAviso, sinAviso = "0197a000-0000-7000-8000-0000000000f5", "0197a000-0000-7000-8000-0000000000f6"
	datosArchivo(m)["programadas"] = []any{base, otra(conAviso, "Gi0/5"), otra(sinAviso, "Gi0/9")}
	s := b.simular(m, true)
	entra := map[string]string{}
	for _, c := range s.Agrega {
		if c.Programada == nil {
			t.Fatalf("sin detalle: %+v", c)
		}
		entra[c.Id] = string(c.Programada.Entra) + " " + textoDe(c.Programada.Aviso) + " " + c.Programada.Accion + " " + c.Programada.Puerto
	}
	if entra[conAviso] != "por_confirmar Se cae el AP de la sala bounce Gi0/5" || entra[sinAviso] != "activa \x00 bounce Gi0/9" {
		t.Fatalf("%q %+v", entra, s.Conflictos)
	}
	if !slices.ContainsFunc(s.Avisos, func(a api.AvisoImportacion) bool {
		return (*a.Textos)["mensaje"].Clave == "importar.aviso.por_confirmar"
	}) {
		t.Fatalf("%+v", s.Avisos)
	}
	b.ej.mu.Lock()
	b.ej.permisos = nil
	b.ej.mu.Unlock()
	if k, r := b.importar(m, s.Huella, true); k != 200 {
		t.Fatal(k, r)
	}
	if slices.ContainsFunc(b.ej.permisos, func(x ordenes.Permiso) bool { return x.ID == conAviso }) {
		t.Fatal("la de aviso no tiene permiso hasta confirmarla")
	}
	var l struct{ Datos []api.Programada }
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/programadas", rol: "admin"}, &l)
	i := slices.IndexFunc(l.Datos, func(p api.Programada) bool { return p.Id.String() == conAviso })
	if i < 0 || l.Datos[i].Activa || l.Datos[i].PorConfirmar == nil || !*l.Datos[i].PorConfirmar || textoDe(l.Datos[i].Aviso) != "Se cae el AP de la sala" {
		t.Fatalf("%+v", l.Datos)
	}

	ruta := "/programadas/" + conAviso + "/confirmar"
	if w := b.pedir(b.conPIN("POST", ruta, map[string]any{})); w.Code != 428 {
		t.Fatal("sin «entiendo», 428:", w.Code, w.Body)
	}
	sinPin := b.conPIN("POST", ruta, map[string]any{"confirmado": true})
	sinPin.cab = nil
	if w := b.pedir(sinPin); w.Code != 401 {
		t.Fatal("sin PIN:", w.Code, w.Body)
	}
	var p api.Programada
	b.bien(b.conPIN("POST", ruta, map[string]any{"confirmado": true}), &p)
	if !p.Activa || (p.PorConfirmar != nil && *p.PorConfirmar) || p.Aviso != nil || p.Quien != "admin" {
		t.Fatalf("%+v", p)
	}
	if !slices.ContainsFunc(b.ej.permisos, func(x ordenes.Permiso) bool { return x.ID == conAviso && x.Confirmado && x.Quien == "admin" }) {
		t.Fatal("confirmada sin permiso del ejecutor", b.ej.permisos)
	}
	for _, id := range []string{conAviso, sinAviso} { // ya no está por confirmar, o nunca lo estuvo
		if w := b.pedir(b.conPIN("POST", "/programadas/"+id+"/confirmar", map[string]any{"confirmado": true})); w.Code != 409 || !strings.Contains(w.Body.String(), "error.programada.no_por_confirmar") {
			t.Fatal(id, w.Code, w.Body)
		}
	}
	if w := b.pedir(b.conPIN("POST", "/programadas/0197a000-0000-7000-8000-0000000000ff/confirmar", map[string]any{"confirmado": true})); w.Code != 404 {
		t.Fatal(w.Code, w.Body)
	}
}

// Importar la propia exportación no toca una programada activa en un puerto con aviso: no «cambia», sigue activa y
// conserva su permiso. Solo las nuevas o las que cambian, con aviso, entran por confirmar.
func TestIdaYVueltaConservaLaProgramadaConAviso(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	b.ej.mu.Lock()
	b.ej.avisos = map[string]string{"Gi0/5": "Se cae el AP de la sala"}
	b.ej.mu.Unlock()
	b.s.Acciones.Refrescar()
	var p api.Programada
	b.bien(b.conPIN("POST", "/programadas", map[string]any{"accion": "bounce", "puerto": "Gi0/5", "cuando": map[string]any{"tipo": "semanal", "hora": "04:00", "dias": []string{"lunes"}}, "confirmado": true}), &p)
	_, m := b.exportar()
	s := b.simular(m, true)
	if len(s.Agrega)+len(s.Cambia)+len(s.Quita)+len(s.Conflictos) != 0 {
		t.Fatalf("la propia exportación no cambia nada: %+v", s)
	}
	b.ej.mu.Lock()
	b.ej.pidio = nil
	b.ej.mu.Unlock()
	if k, r := b.importar(m, s.Huella, true); k != 200 {
		t.Fatal(k, r)
	}
	if slices.Contains(b.ej.pidio, "DELETE /permisos/"+p.Id.String()) {
		t.Fatal("le quitó el permiso")
	}
	x, err := b.s.Agenda.Una(ctx, p.Id.String())
	if err != nil || !x.Activa || x.PorConfirmar {
		t.Fatalf("%+v %v", x, err)
	}
}

// 0.2: las medidas del piso van y vuelven en el archivo; el fondo (una imagen aparte) no viaja y el piso que ya existe conserva el suyo.
func TestMedidasDelPisoVanYVuelven(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar() // pb con fondo
	b.bien(pedido{metodo: "PUT", ruta: prefijo + "/casa/pisos/pb", rol: "admin", cuerpo: map[string]any{"titulo": "Planta baja", "anchoCm": 800, "fondoCm": 1000}}, nil)
	_, m := b.exportar()
	p := datosArchivo(m)["pisos"].([]any)[0].(map[string]any)
	if p["anchoCm"] != float64(800) || p["fondoCm"] != float64(1000) || p["fondo"] != nil {
		t.Fatalf("%v", p)
	}
	p["anchoCm"] = 900
	p["cuartos"] = p["cuartos"].([]any)[:1] // el otro cuarto es hostil a propósito y no se puede volver a guardar
	importa := func() {
		t.Helper()
		if c, x := b.importar(m, b.simular(m, false).Huella, false); c != 200 {
			t.Fatal(c, x)
		}
	}
	importa()
	pb, _ := b.s.piso("pb")
	if pb.AnchoCm == nil || *pb.AnchoCm != 900 || *pb.FondoCm != 1000 || pb.Fondo == nil {
		t.Fatalf("%+v", pb)
	}
	delete(p, "anchoCm")
	delete(p, "fondoCm")
	p["titulo"] = "Otra"
	importa()
	if pb, _ = b.s.piso("pb"); pb.AnchoCm == nil || *pb.AnchoCm != 900 || pb.Fondo == nil || pb.Titulo != "Otra" {
		t.Fatalf("sin medidas en el archivo, se quedan las de aquí: %+v", pb)
	}
}

// Audit 0.3 N1: an 8 MB file of «{}» in datos.equipos took the núcleo's heap to 4.6 GB (512 KB: 479 MB). The size of what a file
// would become is checked before decoding it.
func TestImportarConDemasiadosElementos(t *testing.T) {
	b := nuevoBanco(t)
	gasta := func(c string) (uint64, *httptest.ResponseRecorder) {
		var antes, despues runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&antes)
		w := b.pedir(pedido{metodo: "POST", ruta: "/api/v1/ajustes/importar/simulacro", rol: "admin", cuerpo: c})
		runtime.ReadMemStats(&despues)
		return despues.TotalAlloc - antes.TotalAlloc, w
	}
	base, _ := gasta(`{"formato":1}`) // what any request costs in this test bench (it rereads the contract)
	for _, c := range []string{
		`{"formato":1,"datos":{"equipos":[` + strings.Repeat(`{},`, 200_000) + `{}]}}`,
		`{"formato":1,"datos":{"equipos":[` + strings.Repeat(`[`, 200) + strings.Repeat(`]`, 200) + `]}}`,
	} {
		d, w := gasta(c)
		if w.Code != 400 || !strings.Contains(w.Body.String(), "error.importar.demasiados") {
			t.Fatalf("%d %.300s", w.Code, w.Body)
		}
		if d > base+16<<20 {
			t.Fatalf("allocated %d MB more than a tiny request to say no", (d-base)>>20)
		}
	}
}

func TestMedirJSON(t *testing.T) {
	lista := func(n int) string { return "[" + strings.TrimSuffix(strings.Repeat("1,", n), ",") + "]" }
	objeto := func(n int) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, `"k%d":1,`, i)
		}
		return "{" + strings.TrimSuffix(b.String(), ",") + "}"
	}
	for c, bien := range map[string]bool{lista(maxElementos): true, lista(maxElementos + 1): false, objeto(maxElementos): true, objeto(maxElementos + 1): false,
		strings.Repeat("[", maxHondo) + strings.Repeat("]", maxHondo): true, strings.Repeat("[", maxHondo+1) + strings.Repeat("]", maxHondo+1): false} {
		if err := medirJSON([]byte(c)); (err == nil) != bien {
			t.Errorf("%.40s…: %v", c, err)
		}
	}
}

// Audit 0.3: importing accepted floor ids that the API then rejects (so the floor could never be edited); now the same rule.
func TestImportarIdDePisoComoLaAPI(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	_, m := b.exportar()
	d := datosArchivo(m)
	otro := func(id string) {
		d["pisos"] = append(d["pisos"].([]any)[:1], map[string]any{"id": id, "titulo": "Azotea", "alturaCm": 260, "muros": []any{}, "cuartos": []any{}, "dibujo": map[string]any{}})
	}
	otro("azotea")
	if w := b.pedir(pedido{metodo: "POST", ruta: "/api/v1/ajustes/importar/simulacro", rol: "admin", cuerpo: m}); w.Code != 200 {
		t.Fatalf("a good id: %d %.300s", w.Code, w.Body)
	}
	otro("Planta Baja")
	if w := b.pedir(pedido{metodo: "POST", ruta: "/api/v1/ajustes/importar/simulacro", rol: "admin", cuerpo: m}); w.Code != 400 {
		t.Fatalf("%d %.300s", w.Code, w.Body)
	}
}
