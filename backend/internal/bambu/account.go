// Package bambu talks to the 3D printer through the Bambu cloud's MQTT (ADR 0002): it reads its state, downloads the preview and switches the light.
// The token never shows up in errors or logs: the errors here are fixed texts.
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

// ErrRejected: the cloud did not accept the identity. No retry until a restart with another token.
var ErrRejected = errors.New("Link the printer again: the Bambu cloud rejected the token")

var (
	errConnection = errors.New("no connection to the Bambu cloud")
	hostShape     = regexp.MustCompile(`^[a-z0-9-]+\.mqtt\.bambulab\.com:8883$`)
	uidShape      = regexp.MustCompile(`^[0-9]{1,20}$`)
	serialShape   = regexp.MustCompile(`^[0-9A-Za-z]{8,32}$`)
	tokenShape    = regexp.MustCompile(`^[!-~]+$`)
	shapeID       = regexp.MustCompile(`^tonatiuh-[0-9a-f]{16}$`)
)

// Account is what the cloud is entered with.
type Account struct {
	Server, UID, Serial, ClientID string
	Token                         logging.Secret
	TLS                           *tls.Config
}

// NewAccount comes from the secrets file (BAMBU_UID, BAMBU_SERIAL, BAMBU_TOKEN). The token can only go to the Bambu cloud.
func NewAccount(server, clientPath string, s map[string]logging.Secret) (Account, error) {
	c := Account{Server: server, UID: s["BAMBU_UID"].Value(), Serial: s["BAMBU_SERIAL"].Value(), Token: s["BAMBU_TOKEN"], TLS: &tls.Config{MinVersion: tls.VersionTLS12}}
	switch {
	case !hostShape.MatchString(server):
		return Account{}, errors.New("bambu: the server must be something.mqtt.bambulab.com:8883")
	case !uidShape.MatchString(c.UID), !serialShape.MatchString(c.Serial), !tokenShape.MatchString(c.Token.Value()), len(c.Token.Value()) > 4096:
		return Account{}, errors.New("bambu: BAMBU_UID, BAMBU_SERIAL or BAMBU_TOKEN is missing or wrong in the secrets file")
	}
	var err error
	c.ClientID, err = uniqueClient(clientPath)
	return c, err
}

// uniqueClient is this installation's client_id: random, saved the first time. Reused by another program, the cloud would cut one of the two off.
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

// open connects and subscribes to the report.
func (c Account) open(ctx context.Context) (*mqtt.Connection, error) {
	x, err := mqtt.Connect(ctx, mqtt.Options{Dir: c.Server, ClientID: c.ClientID, User: "u_" + c.UID, Password: c.Token, TLS: c.TLS})
	if err != nil {
		return nil, clean(err)
	}
	if err := x.Subscribe(c.report()); err != nil {
		x.Close()
		return nil, clean(err) // a denied subscription is a rejection: retrying does not help
	}
	return x, nil
}

// clean leaves a fixed text: the original may carry addresses.
func clean(err error) error {
	if errors.Is(err, mqtt.ErrRejected) {
		return ErrRejected
	}
	return errConnection
}
