package sesiones

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Argon2id con los mínimos de OWASP: 19 MiB, 2 pasadas, 1 hilo. Un solo cálculo a la vez (memoria del servidor).
const (
	memoriaKiB  = 19 * 1024
	pasadas     = 2
	hilos       = 1
	largoSal    = 16
	largoClave  = 32
	minimoClave = 12
	maximoClave = 200
)

var turno = make(chan struct{}, 1)

func calcular(ctx context.Context, contrasena string, sal []byte, t, m uint32, p uint8) ([]byte, error) {
	select {
	case turno <- struct{}{}:
		defer func() { <-turno }()
		return argon2.IDKey([]byte(contrasena), sal, t, m, p, largoClave), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func hashear(ctx context.Context, contrasena string) (string, error) {
	sal := make([]byte, largoSal)
	_, _ = rand.Read(sal) // crypto/rand nunca falla: aborta el programa
	k, err := calcular(ctx, contrasena, sal, pasadas, memoriaKiB, hilos)
	if err != nil {
		return "", err
	}
	e := base64.RawStdEncoding.EncodeToString
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, memoriaKiB, pasadas, hilos, e(sal), e(k)), nil
}

func coincide(ctx context.Context, contrasena, guardado string) (bool, error) {
	partes := strings.Split(guardado, "$")
	var v, m, t uint32
	var p uint8
	if len(partes) != 6 || partes[1] != "argon2id" {
		return false, fmt.Errorf("hash de contraseña con formato desconocido")
	}
	if _, err := fmt.Sscanf(partes[2], "v=%d", &v); err != nil || v != argon2.Version {
		return false, fmt.Errorf("versión de argon2 desconocida")
	}
	if _, err := fmt.Sscanf(partes[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil || m > 64*1024 || t > 10 || t == 0 || p == 0 {
		return false, fmt.Errorf("parámetros de argon2 inválidos")
	}
	sal, err1 := base64.RawStdEncoding.DecodeString(partes[4])
	k, err2 := base64.RawStdEncoding.DecodeString(partes[5])
	if err1 != nil || err2 != nil || len(k) != largoClave {
		return false, fmt.Errorf("hash de contraseña dañado")
	}
	dado, err := calcular(ctx, contrasena, sal, t, m, p)
	return err == nil && subtle.ConstantTimeCompare(dado, k) == 1, err
}

// secreto nuevo (256 bits) y su huella; solo la huella se guarda.
func secretoNuevo() (string, []byte) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	s := base64.RawURLEncoding.EncodeToString(b)
	return s, huella(s)
}

func huella(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}
