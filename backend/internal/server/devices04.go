package server

import (
	"context"
	"fmt"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/connector"
	"tonatiuh/backend/internal/devices"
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
		t := texts.Texts{}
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

// NetworkControllers: the latest reading of each router or controller connector with a block. None is compiled in yet (connectors.yaml,
// upcoming): each one adds itself here when it is built.
func (s *Server) NetworkControllers(context.Context, api.NetworkControllersRequestObject) (api.NetworkControllersResponseObject, error) {
	return api.NetworkControllers200JSONResponse{}, nil
}
