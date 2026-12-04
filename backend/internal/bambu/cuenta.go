// Package bambu habla con la impresora 3D por el MQTT de la nube de Bambu (ADR 0002): lee su estado, baja la portada y cambia la luz.
// El token nunca sale en errores ni registros: los errores de aquí son textos fijos.
package bambu

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"regexp"

	"tonatiuh/backend/internal/mqtt"
	"tonatiuh/backend/internal/registro"
)

// ErrRechazada: la nube no aceptó la identidad. No se reintenta hasta reiniciar con otro token.
var ErrRechazada = errors.New("Vuelve a vincular la impresora: la nube de Bambu rechazó el token")

var (
	errConexion = errors.New("sin conexión con la nube de Bambu")
	formaHost   = regexp.MustCompile(`^[a-z0-9-]+\.mqtt\.bambulab\.com:8883$`)
	formaUID    = regexp.MustCompile(`^[0-9]{1,20}$`)
	formaSerie  = regexp.MustCompile(`^[0-9A-Za-z]{8,32}$`)
	formaToken  = regexp.MustCompile(`^[!-~]+$`)
	formaID     = regexp.MustCompile(`^tonatiuh-[0-9a-f]{16}$`)
)

// Cuenta con la que se entra a la nube.
type Cuenta struct {
	Servidor, UID, Serie, ClienteID string
	Token                           registro.Secreto
	TLS                             *tls.Config
}

// NuevaCuenta sale del archivo de secretos (BAMBU_UID, BAMBU_SERIE, BAMBU_TOKEN). El token solo puede ir a la nube de Bambu.
func NuevaCuenta(servidor, rutaCliente string, s map[string]registro.Secreto) (Cuenta, error) {
	c := Cuenta{Servidor: servidor, UID: s["BAMBU_UID"].Valor(), Serie: s["BAMBU_SERIE"].Valor(), Token: s["BAMBU_TOKEN"], TLS: &tls.Config{MinVersion: tls.VersionTLS12}}
	switch {
	case !formaHost.MatchString(servidor):
		return Cuenta{}, errors.New("bambu: el servidor debe ser algo.mqtt.bambulab.com:8883")
	case !formaUID.MatchString(c.UID), !formaSerie.MatchString(c.Serie), !formaToken.MatchString(c.Token.Valor()), len(c.Token.Valor()) > 4096:
		return Cuenta{}, errors.New("bambu: faltan o están mal BAMBU_UID, BAMBU_SERIE o BAMBU_TOKEN en el archivo de secretos")
	}
	var err error
	c.ClienteID, err = clienteUnico(rutaCliente)
	return c, err
}

// clienteUnico es el client_id de esta instalación: al azar, se guarda la primera vez. Repetido en otro programa, la nube cortaría a uno de los dos.
func clienteUnico(ruta string) (string, error) {
	d, err := os.ReadFile(ruta)
	if err == nil && formaID.Match(d) {
		return string(d), nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	id := "tonatiuh-" + hex.EncodeToString(b)
	if err := os.MkdirAll(filepath.Dir(ruta), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(ruta+".nuevo", []byte(id), 0o600); err != nil {
		return "", err
	}
	return id, os.Rename(ruta+".nuevo", ruta)
}

func (c Cuenta) reporte() string  { return "device/" + c.Serie + "/report" }
func (c Cuenta) peticion() string { return "device/" + c.Serie + "/request" }

// abrir conecta y se suscribe al reporte.
func (c Cuenta) abrir(ctx context.Context) (*mqtt.Conexion, error) {
	x, err := mqtt.Conectar(ctx, mqtt.Opciones{Dir: c.Servidor, ClienteID: c.ClienteID, Usuario: "u_" + c.UID, Contrasena: c.Token, TLS: c.TLS})
	if err != nil {
		return nil, limpio(err)
	}
	if err := x.Suscribir(c.reporte()); err != nil {
		x.Cerrar()
		return nil, errConexion
	}
	return x, nil
}

// limpio deja un texto fijo: el original puede llevar direcciones.
func limpio(err error) error {
	if errors.Is(err, mqtt.ErrRechazado) {
		return ErrRechazada
	}
	return errConexion
}
