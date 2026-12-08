package ejecutor

import (
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/firma"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/snmp/agentefalso"
)

var local = netip.MustParseAddr("127.0.0.1")

// mandar hace de switch: WRQ y bloques; repite cada bloque para probar duplicados.
func mandar(t *testing.T, puerto int, nombre string, datos []byte, duplica bool) {
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Error(err)
		return
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	a := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: puerto}
	c.WriteToUDP(append([]byte{0, opWRQ}, nombre+"\x00octet\x00"...), a)
	buf := make([]byte, 600)
	for n := uint16(0); ; n++ {
		for { // espera el acuse n
			k, de, err := c.ReadFromUDP(buf)
			if err != nil {
				return
			}
			if buf[1] == opERROR {
				return
			}
			if k == 4 && buf[1] == opACK && binary.BigEndian.Uint16(buf[2:]) == n {
				a = de
				break
			}
		}
		if int(n)*bloque > len(datos) {
			return
		}
		parte := datos[int(n)*bloque : min(len(datos), int(n+1)*bloque)]
		p := append(binary.BigEndian.AppendUint16([]byte{0, opDATA}, n+1), parte...)
		c.WriteToUDP(p, a)
		if duplica {
			c.WriteToUDP(p, a)
		}
		if len(parte) < bloque {
			c.ReadFromUDP(buf)
			return
		}
	}
}

func recibir(t *testing.T, datos []byte, nombre, origen string, d time.Duration) ([]byte, error) {
	t.Helper()
	r, err := abrirReceptor(netip.AddrPortFrom(local, 0), netip.MustParseAddr(origen), "secreto")
	if err != nil {
		t.Fatal(err)
	}
	defer r.cerrar()
	c, fin := context.WithTimeout(ctx, d)
	defer fin()
	go mandar(t, r.con.LocalAddr().(*net.UDPAddr).Port, nombre, datos, true)
	return r.esperar(c)
}

func TestTFTP(t *testing.T) {
	for _, n := range []int{0, 1, 511, 512, 513, 5000} {
		x := bytes.Repeat([]byte{'a'}, n)
		d, err := recibir(t, x, "secreto", "127.0.0.1", 5*time.Second)
		if err != nil || !bytes.Equal(d, x) {
			t.Fatal(n, len(d), err)
		}
	}
	if _, err := recibir(t, []byte("x"), "otro", "127.0.0.1", 300*time.Millisecond); err == nil {
		t.Fatal("aceptó otro nombre")
	}
	if _, err := recibir(t, []byte("x"), "secreto", "192.0.2.1", 300*time.Millisecond); err == nil {
		t.Fatal("aceptó otra IP")
	}
	if _, err := recibir(t, make([]byte, maxConfig+1), "secreto", "127.0.0.1", 20*time.Second); err == nil || !strings.Contains(err.Error(), "grande") {
		t.Fatal(err)
	}
}

func TestCopiarPorElServidor(t *testing.T) {
	b := nuevoBanco(t)
	s, err := net.ListenPacket("udp4", "127.0.0.1:0") // un puerto libre para el receptor
	if err != nil {
		t.Fatal(err)
	}
	puerto := s.LocalAddr().(*net.UDPAddr).Port
	s.Close()
	fila := map[string]any{}
	b.ag.Reaccionar(func(v map[string]any, e agentefalso.Escritura) (bool, error) {
		if p := strings.SplitN(strings.TrimPrefix(e.OID, oidCopia+"."), ".", 2); len(p) == 2 {
			fila[p[0]] = e.Valor
			if p[0] == "14" && e.Valor == 4 {
				if fila["5"] != agentefalso.IP("127.0.0.1") || fila["2"] != 1 {
					t.Errorf("%v", fila)
				}
				go mandar(t, puerto, fila["6"].(string), []byte("hostname EJ "+map[any]string{3: "arranque", 4: "corriendo"}[fila["3"]]+"\nend\n"), false)
			}
		}
		return false, nil
	})
	c := &Copiador{Acciones: b.a, E: b.cliente, Switch: local, Escucha: netip.AddrPortFrom(local, uint16(puerto)), Propia: local, Publicado: true}
	ruta := filepath.Join(t.TempDir(), "e.sock")
	l, err := firma.Escuchar(ruta)
	if err != nil {
		t.Fatal(err)
	}
	llave := firma.Llave("0123456789abcdef0123456789abcdef")
	srv := &http.Server{Handler: firma.Exigir(llave, time.Now, Servidor(b.a.guardia, b.a, c, &Luz{}, nil))}
	go srv.Serve(l)
	defer srv.Close()
	cl := firma.NuevoCliente(ruta, llave)
	for _, cual := range []string{ordenes.Corriendo, ordenes.Arranque} {
		var d []byte
		if err := cl.Pedir(ctx, "POST", "/config/"+cual, nil, &d); err != nil || !strings.Contains(string(d), cual) {
			t.Fatal(string(d), err)
		}
		if w := b.ag.Escrituras(); w[len(w)-1].Valor != 6 {
			t.Fatal("la fila de la copia no se destruyó")
		}
	}
	if r := strings.Join(b.a.leida.renglones, " "); !strings.Contains(r, "corriendo") || strings.Contains(r, "arranque") {
		t.Error("para decidir vale lo que corre:", r)
	}
	if err := cl.Pedir(ctx, "POST", "/config/otra", nil, nil); codigo(err) != 400 {
		t.Fatal(err)
	}
	if err := cl.Pedir(ctx, "POST", "/pin", ordenes.PIN{PIN: pin}, nil); err != nil {
		t.Fatal(err)
	}
	if err := cl.Pedir(ctx, "POST", "/pin", ordenes.PIN{PIN: "1"}, nil); codigo(err) != 401 {
		t.Fatal(err)
	}
	p := "Gi0/5"
	o := ordenes.Accion{ID: ids.Nuevo(), Accion: "apagar", Puerto: &p, PIN: pin, Origen: lan}
	var e ordenes.Estado
	if err := cl.Pedir(ctx, "POST", "/acciones", o, &e); err != nil || e.Fase != ordenes.EnCurso {
		t.Fatal(e, err)
	}
	b.a.Esperar()
	if err := cl.Pedir(ctx, "GET", "/acciones/"+o.ID, nil, &e); err != nil || e.Fase != ordenes.Hecha {
		t.Fatal(e, err)
	}
	var d []ordenes.Disponible
	if err := cl.Pedir(ctx, "GET", "/disponibles", nil, &d); err != nil || len(d) == 0 {
		t.Fatal(err)
	}
	var pr map[string]ordenes.Protegido
	if err := cl.Pedir(ctx, "GET", "/protegidos", nil, &pr); err != nil || len(pr["Gi0/7"].Bloquea) != 6 {
		t.Fatal(pr, err)
	}
}

// Sin un TFTP propio al que llegue el switch, pedirle la copia la mandaría al receptor de otro: no se le escribe nada.
func TestSinTFTPPropioNoSeLePideNada(t *testing.T) {
	b := nuevoBanco(t)
	c := &Copiador{E: b.cliente, Switch: local, Escucha: netip.MustParseAddrPort("127.0.0.1:6969"), Propia: local}
	n := len(b.ag.Escrituras())
	for _, cual := range []string{ordenes.Corriendo, ordenes.Arranque} {
		if _, err := c.Copiar(ctx, cual); fallo.De(err) == nil || fallo.De(err).Codigo != "sin_tftp" || fallo.De(err).Mensaje != "Todavía no se puede leer lo que corre ahora: la app anterior usa el puerto de copias. Puedes comparar respaldos guardados." || fallo.De(err).HTTP != 503 {
			t.Fatal(err)
		}
	}
	if len(b.ag.Escrituras()) != n {
		t.Fatal("se le escribió al switch")
	}
	w := httptest.NewRecorder()
	Servidor(b.a.guardia, b.a, c, &Luz{}, nil).ServeHTTP(w, httptest.NewRequest("GET", "/config", nil))
	if w.Code != 503 || !strings.Contains(w.Body.String(), "sin_tftp") {
		t.Fatal(w.Code, w.Body)
	}
	c.Publicado = true
	w = httptest.NewRecorder()
	Servidor(b.a.guardia, b.a, c, &Luz{}, nil).ServeHTTP(w, httptest.NewRequest("GET", "/config", nil))
	if w.Code >= 300 {
		t.Fatal(w.Code, w.Body)
	}
	c.Publicado, c.Escucha = false, netip.MustParseAddrPort("0.0.0.0:69") // escucha él mismo en el 69
	if err := c.Listo(); err != nil {
		t.Fatal(err)
	}
}

// Mutación tftp.go: durante la transferencia solo vale el DATA del mismo que mandó el WRQ. Lo recibido alimenta lo que corre en el
// switch, con lo que se deciden los planes.
func TestTFTPSoloDelQueEmpezo(t *testing.T) {
	r, err := abrirReceptor(netip.AddrPortFrom(local, 0), local, "secreto")
	if err != nil {
		t.Fatal(err)
	}
	defer r.cerrar()
	c, fin := context.WithTimeout(ctx, 5*time.Second)
	defer fin()
	go func() {
		sw, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Error(err)
			return
		}
		defer sw.Close()
		otro, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}) // misma IP, otro puerto
		if err != nil {
			t.Error(err)
			return
		}
		defer otro.Close()
		sw.SetDeadline(time.Now().Add(5 * time.Second))
		sw.WriteToUDP(append([]byte{0, opWRQ}, "secreto\x00octet\x00"...), &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: r.con.LocalAddr().(*net.UDPAddr).Port})
		buf := make([]byte, 600)
		_, a, err := sw.ReadFromUDP(buf) // ACK 0, desde el puerto de la transferencia
		if err != nil {
			t.Error(err)
			return
		}
		otro.WriteToUDP(append([]byte{0, opDATA, 0, 1}, "metido"...), a)
		time.Sleep(200 * time.Millisecond)
		sw.WriteToUDP(append([]byte{0, opDATA, 0, 1}, "bueno"...), a)
		sw.ReadFromUDP(buf)
	}()
	d, err := r.esperar(c)
	if err != nil || string(d) != "bueno" || r.ignorados != 1 { // audit 0.3: what is ignored is counted
		t.Fatalf("%q %v %d", d, err, r.ignorados)
	}
}
