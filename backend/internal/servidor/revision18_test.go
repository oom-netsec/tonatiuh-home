package servidor

import (
	"testing"
)

// 1.18 (corrida de referencia de Release): con el cupo de entradas lleno, una petición con la galleta de una sesión ya cerrada da 401,
// no 429: el cupo solo frena el login.
func TestGalletaCerradaConCupoLlenoEs401(t *testing.T) {
	b := nuevoBanco(t)
	b.conLimite = true
	entrar := func() (int, string) {
		w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/sesion", cuerpo: map[string]string{"usuario": "lector", "contrasena": clave}})
		g := ""
		if c := w.Result().Cookies(); len(c) > 0 {
			g = c[0].Value
		}
		return w.Code, g
	}
	_, primera := entrar()
	for range 30 {
		if c, _ := entrar(); c == 429 {
			break
		}
	}
	if c, _ := entrar(); c != 429 {
		t.Fatal("el cupo no se llenó:", c)
	}
	b.galleta["cerrada"] = primera
	if w := b.pedir(pedido{metodo: "DELETE", ruta: prefijo + "/sesion", rol: "cerrada"}); w.Code != 204 {
		t.Fatal("cerrar:", w.Code, w.Body)
	}
	for _, r := range []string{"/casa", "/sesion", "/equipos"} {
		if w := b.pedir(pedido{metodo: "GET", ruta: prefijo + r, rol: "cerrada"}); w.Code != 401 {
			t.Errorf("%s con la galleta cerrada: %d %s", r, w.Code, w.Body)
		}
	}
}
