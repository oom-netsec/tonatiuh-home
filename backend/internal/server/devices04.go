package server

import (
	"context"
	"fmt"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/connector"
	"tonatiuh/backend/internal/devices"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/sessions"
	"tonatiuh/backend/internal/texts"
)

// SupportedDevices: the catalog of devices.yaml, as it is compiled in.
func (s *Server) SupportedDevices(context.Context, api.SupportedDevicesRequestObject) (api.SupportedDevicesResponseObject, error) {
	r := api.SupportedDevices200JSONResponse{}
	for _, d := range devices.List() {
		_, available := connector.From(d.Connector)
		x := api.SupportedDevice{Id: d.ID, Brand: d.Brand, Family: d.Family, Models: d.Models, Connector: d.Connector, Available: available, Guide: d.Guide,
			Sees: d.Sees, Misses: d.Misses, Steps: d.Steps}
		if v := d.Verified; v != nil {
			x.Verified = &struct {
				Level    api.SupportedDeviceVerifiedLevel `json:"level"`
				TestedOn string                           `json:"testedOn"`
				Tonatiuh string                           `json:"tonatiuh"`
			}{api.SupportedDeviceVerifiedLevel(v.Level), v.TestedOn, v.Tonatiuh}
		}
		t := texts.Texts{"family": texts.T("device." + d.ID + ".family")}
		if d.Brand == "any" { // a brand's name is not translated; «any» is
			t = t.Con("brand", texts.T("device.brand.any"))
		}
		for part, l := range map[string][]string{"sees": d.Sees, "misses": d.Misses, "steps": d.Steps} {
			for i := range l {
				t = t.Con(fmt.Sprint(part, ".", i), texts.T(fmt.Sprint("device.", d.ID, ".", part, ".", i)))
			}
		}
		x.Texts = inAPI(t)
		r = append(r, x)
	}
	return r, nil
}

// NetworkControllers: the latest reading of each router or controller connector the collector runs (its source exists) or that has
// delivered; with an error, data is the last good one.
func (s *Server) NetworkControllers(ctx context.Context, _ api.NetworkControllersRequestObject) (api.NetworkControllersResponseObject, error) {
	r := api.NetworkControllers200JSONResponse{}
	f, sources := s.LiveHub.Snapshot(), map[string]*string{}
	admin := de(ctx).ses.Role == sessions.Admin
	for _, x := range s.LiveHub.Sources() {
		sources[x.ID] = x.Error
		if !admin { // as in /settings/sources: the raw error carries addresses, users and URLs
			sources[x.ID] = publicError(x.Error)
		}
	}
	for _, id := range reading.Controllers {
		c, read := f.Controllers[id]
		e, running := sources[id]
		if !read && !running {
			continue
		}
		x := api.ControllerReading{Connector: api.ControllerReadingConnector(id), Error: e}
		if k := errorText(e); k != nil { // as /settings/sources
			x.Texts = inAPI(texts.Texts{"error": *k})
		}
		if read {
			d, err := pass[api.NetworkData](c.Data)
			if err != nil {
				return nil, err
			}
			x.When, x.Data = &c.Read, &d
		}
		r = append(r, x)
	}
	return r, nil
}
