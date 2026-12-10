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

	"tonatiuh/backend/internal/atomic"
	"tonatiuh/backend/internal/logging"
	"tonatiuh/backend/internal/mqtt"
)

// ErrRechazada: la nube no aceptó la identidad. No se reintenta hasta reiniciar con otro token.
var ErrRejected = errors.New("Vuelve a vincular la impresora: la nube de Bambu rechazó el token")

var (
	errConnection = errors.New("sin conexión con la nube de Bambu")
	hostShape     = regexp.MustCompile(`^[a-z0-9-]+\.mqtt\.bambulab\.com:8883$`)
	uidShape      = regexp.MustCompile(`^[0-9]{1,20}$`)
	serialShape   = regexp.MustCompile(`^[0-9A-Za-z]{8,32}$`)
	tokenShape    = regexp.MustCompile(`^[!-~]+$`)
	shapeID       = regexp.MustCompile(`^tonatiuh-[0-9a-f]{16}$`)
)

// Cuenta con la que se entra a la nube.
type Account struct {
	Server, UID, Serial, ClientID string
	Token                         logging.Secret
	TLS                           *tls.Config
}

// NuevaCuenta sale del archivo de secretos (BAMBU_UID, BAMBU_SERIE, BAMBU_TOKEN). El token solo puede ir a la nube de Bambu.
func NewAccount(server, clientPath string, s map[string]logging.Secret) (Account, error) {
	c := Account{Server: server, UID: s["BAMBU_UID"].Value(), Serial: s["BAMBU_SERIAL"].Value(), Token: s["BAMBU_TOKEN"], TLS: &tls.Config{MinVersion: tls.VersionTLS12}}
	switch {
	case !hostShape.MatchString(server):
		return Account{}, errors.New("bambu: el servidor debe ser algo.mqtt.bambulab.com:8883")
	case !uidShape.MatchString(c.UID), !serialShape.MatchString(c.Serial), !tokenShape.MatchString(c.Token.Value()), len(c.Token.Value()) > 4096:
		return Account{}, errors.New("bambu: faltan o están mal BAMBU_UID, BAMBU_SERIE o BAMBU_TOKEN en el archivo de secretos")
	}
	var err error
	c.ClientID, err = uniqueClient(clientPath)
	return c, err
}

// clienteUnico es el client_id de esta instalación: al azar, se guarda la primera vez. Repetido en otro programa, la nube cortaría a uno de los dos.
func uniqueClient(rpath string) (string, error) {
	d, err := os.ReadFile(rpath)
	if err == nil && shapeID.Match(d) {
		return string(d), nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	id := "tonatiuh-" + hex.EncodeToString(b)
	if err := os.MkdirAll(filepath.Dir(rpath), 0o700); err != nil {
		return "", err
	}
	return id, atomic.Write(rpath, []byte(id), 0o600)
}

func (c Account) report() string  { return "device/" + c.Serial + "/report" }
func (c Account) request() string { return "device/" + c.Serial + "/request" }

// abrir conecta y se suscribe al reporte.
func (c Account) open(ctx context.Context) (*mqtt.Connection, error) {
	x, err := mqtt.Connect(ctx, mqtt.Options{Dir: c.Server, ClientID: c.ClientID, User: "u_" + c.UID, Password: c.Token, TLS: c.TLS})
	if err != nil {
		return nil, clean(err)
	}
	if err := x.Subscribe(c.report()); err != nil {
		x.Close()
		return nil, errConnection
	}
	return x, nil
}

// limpio deja un texto fijo: el original puede llevar direcciones.
func clean(err error) error {
	if errors.Is(err, mqtt.ErrRejected) {
		return ErrRejected
	}
	return errConnection
}
