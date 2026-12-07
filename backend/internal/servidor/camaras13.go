package servidor

import (
	"context"
	"errors"
	"net/netip"
	"sync"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/modulos/casa"
	"tonatiuh/backend/internal/textos"
	"tonatiuh/backend/internal/wsd"
)

// Cámaras ONVIF y RTSP.

// probando: una prueba a la vez en toda la casa.
var probando sync.Mutex

// motivosPrueba: el texto de cada motivo (camara.prueba.<motivo>).
var motivosPrueba = map[string]string{
	"no_contesta": "La cámara no contesta", "credencial": "La cámara no aceptó el usuario o la contraseña", "sin_perfiles": "La cámara no tiene perfiles de video",
	"otra_direccion": "La cámara dio una URL hacia otra dirección: se descarta", "sin_video": "Contesta, pero no hay video por esa URL", "no_entiendo": "La cámara contestó algo que no se entiende",
}

// redDeLaCasa: la importada; sin ella (instalación nueva), la subred que reporta el descubridor.
func (s *Servidor) redDeLaCasa() (netip.Prefix, error) {
	if p := s.Inventario.Foto().Red.Prefijo; p != "" {
		return netip.ParsePrefix(p)
	}
	if r := s.Vivo.Foto().RedVista; r.IsValid() {
		return r, nil
	}
	return netip.Prefix{}, errors.New("todavía no se sabe la red de la casa")
}

// deLaCasa: una IP de la red de la casa que puede ser un aparato.
func (s *Servidor) deLaCasa(ip string) bool {
	red, err := s.redDeLaCasa()
	a, e2 := netip.ParseAddr(ip)
	if err != nil || e2 != nil || !a.Is4() || !red.Contains(a) || a == red.Masked().Addr() || !lectura.IPDeAparato(ip) {
		return false
	}
	ultima := red.Masked().Addr().As4() // la de difusión tampoco es un aparato
	for i := red.Bits(); i < 32; i++ {
		ultima[i/8] |= 1 << (7 - i%8)
	}
	return a != netip.AddrFrom4(ultima)
}

func (s *Servidor) ProbarCamara(ctx context.Context, q api.ProbarCamaraRequestObject) (api.ProbarCamaraResponseObject, error) {
	b := q.Body
	if !s.deLaCasa(b.Ip) {
		return nil, fallo.Invalido("ip", "%s no es una dirección de la casa", b.Ip).T("error.camara.ip_fuera", "ip", b.Ip)
	}
	if b.Ruta != nil && inventario.RutaConClave(*b.Ruta) {
		return nil, fallo.Invalido("ruta", "La ruta lleva usuario o contraseña: van en el secreto de la cámara").T("error.equipo.ruta_clave")
	}
	if !probando.TryLock() {
		return nil, fallo.Demasiados("Ya hay una prueba en curso: espera a que termine").T("error.camara.probar_uno")
	}
	defer probando.Unlock()
	p := casa.Prueba{IP: b.Ip, Tipo: string(b.Tipo), Ruta: b.Ruta, Perfil: b.Perfil, Usuario: b.Usuario, Contrasena: b.Contrasena}
	if b.Puerto != nil {
		p.Puerto = *b.Puerto
	}
	c, fin := context.WithTimeout(ctx, casa.TopeProbar+2*time.Second)
	defer fin()
	var r casa.Resultado
	if err := s.Recolector.Pedir(c, "POST", "/camaras/probar", p, &r); err != nil {
		return nil, sinRecolector(err)
	}
	x := api.ProbarCamara200JSONResponse{Ok: r.OK, Basica: r.Basica, Fabricante: noVacio(r.Fabricante), Modelo: noVacio(r.Modelo), Version: noVacio(r.Version), Serie: noVacio(r.Serie),
		Elegido: noVacio(r.Elegido), Codec: noVacio(r.Codec)}
	for _, l := range r.Perfiles {
		x.Perfiles = append(x.Perfiles, struct {
			Alto   *int    `json:"alto"`
			Ancho  *int    `json:"ancho"`
			Codec  *string `json:"codec"`
			Nombre string  `json:"nombre"`
			Token  string  `json:"token"`
		}{noCeroI(l.Alto), noCeroI(l.Ancho), noVacio(l.Codec), l.Nombre, l.Token})
	}
	if x.Perfiles == nil {
		x.Perfiles = make([]struct {
			Alto   *int    `json:"alto"`
			Ancho  *int    `json:"ancho"`
			Codec  *string `json:"codec"`
			Nombre string  `json:"nombre"`
			Token  string  `json:"token"`
		}, 0)
	}
	if m, hay := motivosPrueba[r.Motivo]; hay && !r.OK {
		x.Motivo = &m
		x.Textos = enAPI(textos.Textos{"motivo": textos.T("camara.prueba." + r.Motivo)})
	}
	return x, nil
}

func noVacio(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func noCeroI(n int) *int {
	if n == 0 {
		return nil
	}
	return &n
}

func (s *Servidor) CamarasDescubiertas(ctx context.Context, _ api.CamarasDescubiertasRequestObject) (api.CamarasDescubiertasResponseObject, error) {
	r, err := s.descubrir(ctx, "GET", "/camaras/descubiertas", esperaConectores)
	return api.CamarasDescubiertas200JSONResponse(r), err
}

func (s *Servidor) DescubrirCamaras(ctx context.Context, _ api.DescubrirCamarasRequestObject) (api.DescubrirCamarasResponseObject, error) {
	r, err := s.descubrir(ctx, "POST", "/camaras/descubrir", 8*time.Second)
	return api.DescubrirCamaras200JSONResponse(r), err
}

// descubrir: lo que contestó la LAN (lo pregunta el recolector), con la MAC que se ve en esa IP y el equipo si ya lo es. Solo propone.
func (s *Servidor) descubrir(ctx context.Context, metodo, ruta string, espera time.Duration) (api.CamarasDescubiertas, error) {
	c, fin := context.WithTimeout(ctx, espera)
	defer fin()
	var w wsd.Resultado
	if err := s.Recolector.Pedir(c, metodo, ruta, nil, &w); err != nil {
		return api.CamarasDescubiertas{}, sinRecolector(err)
	}
	r := api.CamarasDescubiertas{Datos: []api.CamaraDescubierta{}, Cuando: noCero(w.Preguntado)}
	inv := s.Inventario.Foto()
	macDe := map[string]string{}
	if ips, _ := s.ipsAhora(); ips != nil {
		for m, l := range ips {
			for _, ip := range l {
				macDe[ip] = m
			}
		}
	}
	for _, x := range w.Camaras {
		if !s.deLaCasa(x.IP) {
			continue
		}
		d := api.CamaraDescubierta{Ip: x.IP, Puerto: x.Puerto, Nombre: noVacio(x.Nombre), Hardware: noVacio(x.Hardware), Visto: x.Visto}
		if m := macDe[x.IP]; m != "" {
			d.Mac = &m
		}
		equipo := ""
		if d.Mac != nil {
			if e := inv.DeMAC(*d.Mac); e != nil && e.Etapa != inventario.Retirado {
				equipo = e.ID
			}
		}
		if equipo == "" {
			equipo = s.equipoCon(x.IP)
		}
		if equipo != "" {
			d.Equipo = uidP(&equipo)
		}
		r.Datos = append(r.Datos, d)
	}
	return r, nil
}
