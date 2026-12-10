package inventory

import (
	"testing"

	"tonatiuh/backend/internal/fault"
)

// onvif and rtsp streams; the Tapo and Dahua ones don't change.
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
		{{Type: "rtsp"}},                                 // no path
		{{Type: "rtsp", Path: s("stream1")}},             // doesn't start with /
		{{Type: "rtsp", Path: s("/a b")}},                // space
		{{Type: "rtsp", Path: s("/a\nb")}},               // line break
		{{Type: "rtsp", Path: s("/x"), Channel: n(1)}},   // with a channel
		{{Type: "rtsp", Path: s("/x"), Port: n(0)}},      // port 0
		{{Type: "rtsp", Path: s("/x"), Profile: s("p")}}, // profile is onvif's
		{{Type: "onvif", Path: s("/x")}},                 // path is rtsp's
		{{Type: "onvif", Profile: s("a\x00")}},           // profile with a control character
		{{Type: "onvif"}, {Type: "rtsp", Path: s("/x")}}, // only one per device
		{{Type: "tapo", Path: s("/x")}},                  // Tapo takes no path
		{{Type: "dahua", Channel: n(1), Port: n(554)}},   // nor Dahua a port
		{{Type: "onvif"}, {Type: "tapo"}},                // nor do they mix
	} {
		if _, err := v.Create(ctx, yo, New{Name: "c", Type: "camera", Streams: &fl}); code(err) != 400 {
			t.Errorf("%d: %v", i, err)
		}
	}
}

// A path with a user or password in its query is rejected: they go in the camera's secret.
func TestPathWithoutKey(t *testing.T) {
	v, _, _ := open(t)
	for _, r := range []string{"/s?pwd=x", "/s?user=a&x=1", "/s?a=1&Password=x", "/s?usuario=a", "/s?contrasena=b", "/s?passwd=x", "/s?clave=x", "/s?username=a"} {
		fl := []Stream{{Type: "rtsp", Path: &r}}
		_, err := v.Create(ctx, yo, New{Name: "c", Type: "camera", Streams: &fl})
		if f := fault.From(err); f == nil || f.HTTP != 400 || f.Text == nil || f.Text.Key != "error.device.path_with_secret" {
			t.Errorf("%s: %v", r, err)
		}
	}
	if !PathWithKey("/s?pwd=x") || PathWithKey("/cam/realmonitor?channel=1&subtype=1") || PathWithKey("/stream1") {
		t.Error("PathWithKey")
	}
}
