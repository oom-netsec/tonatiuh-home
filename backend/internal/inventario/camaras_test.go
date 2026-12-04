package inventario

import (
	"testing"

	"tonatiuh/backend/internal/fallo"
)

// Contrato 1.13: flujos onvif y rtsp; lo de Tapo y Dahua no cambia.
func TestFlujosOnvifYRtsp(t *testing.T) {
	v, _, _ := abrir(t)
	s := func(x string) *string { return &x }
	n := func(x int) *int { return &x }
	for i, fl := range [][]Flujo{
		{{Tipo: "rtsp", Ruta: s("/stream1")}},
		{{Tipo: "rtsp", Ruta: s("/cam/realmonitor?channel=1&subtype=1"), Puerto: n(8554)}},
		{{Tipo: "onvif"}},
		{{Tipo: "onvif", Perfil: s("perfil_2"), Puerto: n(8080)}},
	} {
		e, err := v.Crear(ctx, yo, Nuevo{Nombre: "c", Tipo: "camara", Flujos: &fl})
		if err != nil || len(e.Flujos) != 1 || e.Flujos[0].Secreto != "falta" {
			t.Errorf("%d: %+v %v", i, e.Flujos, err)
		}
	}
	for i, fl := range [][]Flujo{
		{{Tipo: "rtsp"}},                                 // sin ruta
		{{Tipo: "rtsp", Ruta: s("stream1")}},             // no empieza con /
		{{Tipo: "rtsp", Ruta: s("/a b")}},                // espacio
		{{Tipo: "rtsp", Ruta: s("/a\nb")}},               // renglón
		{{Tipo: "rtsp", Ruta: s("/x"), Canal: n(1)}},     // con canal
		{{Tipo: "rtsp", Ruta: s("/x"), Puerto: n(0)}},    // puerto 0
		{{Tipo: "rtsp", Ruta: s("/x"), Perfil: s("p")}},  // perfil es de onvif
		{{Tipo: "onvif", Ruta: s("/x")}},                 // ruta es de rtsp
		{{Tipo: "onvif", Perfil: s("a\x00")}},            // perfil con control
		{{Tipo: "onvif"}, {Tipo: "rtsp", Ruta: s("/x")}}, // uno solo por equipo
		{{Tipo: "tapo", Ruta: s("/x")}},                  // Tapo no lleva ruta
		{{Tipo: "dahua", Canal: n(1), Puerto: n(554)}},   // ni Dahua puerto
		{{Tipo: "onvif"}, {Tipo: "tapo"}},                // ni se mezcla
	} {
		if _, err := v.Crear(ctx, yo, Nuevo{Nombre: "c", Tipo: "camara", Flujos: &fl}); codigo(err) != 400 {
			t.Errorf("%d: %v", i, err)
		}
	}
}

// Una ruta con usuario o contraseña en la consulta se rechaza: van en el secreto de la cámara (revisión de 1.13).
func TestRutaSinClave(t *testing.T) {
	v, _, _ := abrir(t)
	for _, r := range []string{"/s?pwd=x", "/s?user=a&x=1", "/s?a=1&Password=x", "/s?usuario=a", "/s?contrasena=b", "/s?passwd=x", "/s?clave=x", "/s?username=a"} {
		fl := []Flujo{{Tipo: "rtsp", Ruta: &r}}
		_, err := v.Crear(ctx, yo, Nuevo{Nombre: "c", Tipo: "camara", Flujos: &fl})
		if f := fallo.De(err); f == nil || f.HTTP != 400 || f.Texto == nil || f.Texto.Clave != "error.equipo.ruta_clave" {
			t.Errorf("%s: %v", r, err)
		}
	}
	if !RutaConClave("/s?pwd=x") || RutaConClave("/cam/realmonitor?channel=1&subtype=1") || RutaConClave("/stream1") {
		t.Error("RutaConClave")
	}
}
