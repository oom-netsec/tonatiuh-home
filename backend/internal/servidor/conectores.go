package servidor

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/conector"
	"tonatiuh/backend/internal/informes"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/recolector"
	"tonatiuh/backend/internal/sesiones"
	"tonatiuh/backend/internal/textos"
)

// esperaConectores: lo más que se espera al recolector; si no contesta, cada conector es no_se_sabe (ninguna lectura espera a un aparato).
const esperaConectores = 1500 * time.Millisecond

var gravedad = map[string]int{"ok": 0, "aviso": 1, "caido": 2}

// Conectores: la lista cerrada (conectores.yaml) con lo que dice el recolector de cada uno y, si corre, el estado de su fuente peor.
func (s *Servidor) Conectores(ctx context.Context, _ api.ConectoresRequestObject) (api.ConectoresResponseObject, error) {
	var dichos []recolector.EstadoConector
	c, fin := context.WithTimeout(ctx, esperaConectores)
	err := s.Recolector.Pedir(c, "GET", "/conectores", nil, &dichos)
	fin()
	if err != nil {
		dichos = nil
	}
	bloques, _, _ := conector.LeerBloques(s.rutaBloques()) // ilegible: como sin bloques; el rearme sale pendiente
	por := map[string]recolector.EstadoConector{}
	for _, d := range dichos {
		por[d.ID] = d
	}
	vivas := s.Vivo.Fuentes()
	r := api.Conectores200JSONResponse{}
	for _, f := range conector.Lista() {
		x := api.Conector{Id: f.ID, Version: f.Version, Estado: "no_se_sabe", Falta: []string{}, Fuentes: f.Fuentes, Escribe: []api.ConectorEscribe{}, NoSabe: f.NoSabe}
		x.Tope.LecturaKb, x.Tope.MinimoS = f.Tope.LecturaKb, f.Tope.MinimoS
		x.Descubre = []api.ConectorDescubre{}
		for _, d := range f.Descubre {
			x.Descubre = append(x.Descubre, api.ConectorDescubre(d))
		}
		for _, e := range f.Escribe {
			x.Escribe = append(x.Escribe, api.ConectorEscribe(e))
		}
		x.Reconoce = make([]struct {
			Como   api.ConectorReconoceComo `json:"como"`
			Marca  string                   `json:"marca"`
			Modelo string                   `json:"modelo"`
		}, len(f.Reconoce))
		for i, q := range f.Reconoce {
			x.Reconoce[i].Como, x.Reconoce[i].Marca, x.Reconoce[i].Modelo = api.ConectorReconoceComo(q.Como), q.Marca, q.Modelo
		}
		t := textos.Textos{}
		for i := range f.NoSabe {
			t = t.Con(fmt.Sprint("noSabe.", i), textos.T("conector.nosabe."+strings.ReplaceAll(f.ID, "-", "_")+"."+fmt.Sprint(i)))
		}
		x.Textos = enAPI(t)
		var b *conector.Bloque
		if x, hay := bloques[f.ID]; hay {
			b = &x
		}
		x.Rearme = rearme(b, por[f.ID], err == nil)
		if d, ok := por[f.ID]; ok {
			switch d.Estado {
			case "apagado":
				x.Estado = "apagado"
			case "incompleto":
				x.Estado, x.Falta, x.Error = "incompleto", d.Falta, &d.Error
			case "corre":
				x.MayorKb, x.MayorKbDesde = d.MayorKb, d.MayorKbDesde
				peor := -1
				for i, v := range vivas { // la fuente switch es la de todos los switches: también sw-<clave>
					if _, sw := lectura.ClaveSwitch(v.ID); (slices.Contains(f.Fuentes, v.ID) || sw && slices.Contains(f.Fuentes, lectura.Switch)) &&
						(peor < 0 || gravedad[v.Estado] > gravedad[vivas[peor].Estado]) {
						peor = i
					}
				}
				if peor >= 0 {
					x.Estado, x.Error = api.ConectorEstado(vivas[peor].Estado), vivas[peor].Error
				}
				if d.Error != "" && (x.Estado == "ok" || x.Estado == "no_se_sabe") { // corre, pero dejó algo fuera (un switch mal puesto)
					x.Estado, x.Error = "aviso", &d.Error
				}
			}
		}
		if de(ctx).ses.Rol != sesiones.Admin { // like /ajustes/fuentes: addresses and users only for the admin (audit 0.3 N3)
			x.Error, x.Rearme.Error = errorPublico(x.Error), errorPublico(x.Rearme.Error)
		}
		r = append(r, x)
	}
	return r, nil
}

// cercaDelTope: los conectores cuya entrega más grande pasa de la mitad de su lecturaKb; así se sabe antes de que se descarte
// una. Sin el recolector, ninguno.
func (s *Servidor) cercaDelTope(ctx context.Context) []informes.Hallazgo {
	var dichos []recolector.EstadoConector
	c, fin := context.WithTimeout(ctx, esperaConectores)
	defer fin()
	if s.Recolector.Pedir(c, "GET", "/conectores", nil, &dichos) != nil {
		return nil
	}
	var r []informes.Hallazgo
	for _, d := range dichos {
		f, hay := conector.De(d.ID)
		if !hay || d.MayorKb == nil || f.Tope.LecturaKb <= 0 || *d.MayorKb*2 <= f.Tope.LecturaKb {
			continue
		}
		r = append(r, informes.Hallazgo{Nivel: "revisar", Regla: "conector_cerca_tope", Objeto: d.ID,
			Que:     fmt.Sprintf("La entrega más grande de «%s» fue de %d KB: más de la mitad de su tope (%d KB)", d.ID, *d.MayorKb, f.Tope.LecturaKb),
			Revisar: "Subir su lecturaKb en conectores.yaml antes de que se descarte una lectura",
			Textos:  textos.Textos{"que": textos.T("hallazgo.conector_cerca_tope.que", "conector", d.ID, "kb", *d.MayorKb, "tope", f.Tope.LecturaKb), "revisar": textos.T("hallazgo.conector_cerca_tope.revisar")}})
	}
	return r
}
