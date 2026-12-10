package inventory

import (
	"testing"

	"tonatiuh/backend/internal/fault"
)

// Flujos onvif y rtsp; lo de Tapo y Dahua no cambia.
func TestStreamsOnvifAndRtsp(t *testing.T) {
	v, _, _ := open(t)
	s := func(x string) *string { return &x }
	n := func(x int) *int { return &x }
	for i, fl := range [][]Stream{
		{{Type: "rtsp", Path: s("/stream1")}},
		{{Type: "rtsp", Path: s("/cam/realmonitor?channel=1&subtype=1"), Port: n(8554)}},
		{{Type: "onvif"}},
		{{Type: "onvif", Profile: s("perfil_2"), Port: n(8080)}},
	} {
		e, err := v.Create(ctx, yo, New{Name: "c", Type: "camera", Streams: &fl})
		if err != nil || len(e.Streams) != 1 || e.Streams[0].Secret != "missing" {
			t.Errorf("%d: %+v %v", i, e.Streams, err)
		}
	}
	for i, fl := range [][]Stream{
		{{Type: "rtsp"}},                                 // sin ruta
		{{Type: "rtsp", Path: s("stream1")}},             // no empieza con /
		{{Type: "rtsp", Path: s("/a b")}},                // espacio
		{{Type: "rtsp", Path: s("/a\nb")}},               // renglón
		{{Type: "rtsp", Path: s("/x"), Channel: n(1)}},   // con canal
		{{Type: "rtsp", Path: s("/x"), Port: n(0)}},      // puerto 0
		{{Type: "rtsp", Path: s("/x"), Profile: s("p")}}, // perfil es de onvif
		{{Type: "onvif", Path: s("/x")}},                 // ruta es de rtsp
		{{Type: "onvif", Profile: s("a\x00")}},           // perfil con control
		{{Type: "onvif"}, {Type: "rtsp", Path: s("/x")}}, // uno solo por equipo
		{{Type: "tapo", Path: s("/x")}},                  // Tapo no lleva ruta
		{{Type: "dahua", Channel: n(1), Port: n(554)}},   // ni Dahua puerto
		{{Type: "onvif"}, {Type: "tapo"}},                // ni se mezcla
	} {
		if _, err := v.Create(ctx, yo, New{Name: "c", Type: "camera", Streams: &fl}); code(err) != 400 {
			t.Errorf("%d: %v", i, err)
		}
	}
}

// Una ruta con usuario o contraseña en la consulta se rechaza: van en el secreto de la cámara.
func TestPathWithoutKey(t *testing.T) {
	v, _, _ := open(t)
	for _, r := range []string{"/s?pwd=x", "/s?user=a&x=1", "/s?a=1&Password=x", "/s?user=a", "/s?contrasena=b", "/s?passwd=x", "/s?key=x", "/s?username=a"} {
		fl := []Stream{{Type: "rtsp", Path: &r}}
		_, err := v.Create(ctx, yo, New{Name: "c", Type: "camera", Streams: &fl})
		if f := fault.From(err); f == nil || f.HTTP != 400 || f.Text == nil || f.Text.Key != "error.device.path_with_secret" {
			t.Errorf("%s: %v", r, err)
		}
	}
	if !PathWithKey("/s?pwd=x") || PathWithKey("/cam/realmonitor?channel=1&subtype=1") || PathWithKey("/stream1") {
		t.Error("RutaConClave")
	}
}
