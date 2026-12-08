// Package mantenimiento son las tareas que antes hacía el host con sus unidades y ahora corren dentro del núcleo (0.1): el certificado
// del MQTT de los agentes y la copia cifrada de los datos.
package mantenimiento

import (
	"archive/tar"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"tonatiuh/backend/internal/atomico"

	"filippo.io/age"
)

const (
	vidaCA       = 20 * 365 * 24 * time.Hour
	vidaServidor = 397 * 24 * time.Hour
	antes        = 30 * 24 * time.Hour // se renueva cuando falta menos que esto
	diasCopias   = 183
)

// CertMQTT: la CA propia del broker de los agentes y el certificado del servidor. La CA no cambia: los agentes la guardan una vez.
type CertMQTT struct {
	Carpeta string // ca.crt, ca.key, servidor.crt y servidor.key; mosquitto la monta y recarga al cambiar
	Nombres []string
	IPs     []string
	Ahora   func() time.Time
}

// Revisar crea lo que falte y renueva el del servidor 30 días antes de vencer. Dice si escribió algo.
func (m CertMQTT) Revisar() (bool, error) {
	ahora := m.Ahora()
	ca, llave, hizo, err := m.ca(ahora)
	if err != nil {
		return false, err
	}
	if !hizo {
		if c, err := leerCert(filepath.Join(m.Carpeta, "servidor.crt")); err == nil && c.NotAfter.Sub(ahora) > antes && c.CheckSignatureFrom(ca) == nil {
			return false, nil
		}
	}
	plantilla := &x509.Certificate{Subject: pkix.Name{CommonName: "Tonatiuh MQTT"}, NotBefore: ahora.Add(-time.Hour), NotAfter: ahora.Add(vidaServidor),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, DNSNames: m.Nombres}
	for _, ip := range m.IPs {
		if x := net.ParseIP(ip); x != nil {
			plantilla.IPAddresses = append(plantilla.IPAddresses, x)
		}
	}
	return true, emitir(m.Carpeta, "servidor", plantilla, ca, llave, 0o640) // la lee mosquitto, por grupo
}

// ca: la que hay, o una nueva si no hay.
func (m CertMQTT) ca(ahora time.Time) (*x509.Certificate, *ecdsa.PrivateKey, bool, error) {
	c, err1 := leerCert(filepath.Join(m.Carpeta, "ca.crt"))
	k, err2 := leerLlave(filepath.Join(m.Carpeta, "ca.key"))
	if err1 == nil && err2 == nil {
		return c, k, false, nil
	}
	if !errors.Is(err1, fs.ErrNotExist) || !errors.Is(err2, fs.ErrNotExist) {
		return nil, nil, false, fmt.Errorf("la CA del MQTT está a medias o dañada; no se reemplaza sola: %w", errors.Join(err1, err2))
	}
	p := &x509.Certificate{Subject: pkix.Name{CommonName: "Tonatiuh CA MQTT"}, NotBefore: ahora.Add(-time.Hour), NotAfter: ahora.Add(vidaCA),
		IsCA: true, BasicConstraintsValid: true, MaxPathLenZero: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign}
	if err := emitir(m.Carpeta, "ca", p, nil, nil, 0o600); err != nil {
		return nil, nil, false, err
	}
	c, err1 = leerCert(filepath.Join(m.Carpeta, "ca.crt"))
	k, err2 = leerLlave(filepath.Join(m.Carpeta, "ca.key"))
	return c, k, true, errors.Join(err1, err2)
}

// emitir nombre.key y nombre.crt; sin padre, se firma a sí mismo. La llave primero: el certificado nuevo nunca queda con la vieja.
func emitir(carpeta, nombre string, p, padre *x509.Certificate, llavePadre *ecdsa.PrivateKey, modoLlave os.FileMode) error {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	if p.SerialNumber, err = rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127)); err != nil {
		return err
	}
	if padre == nil {
		padre, llavePadre = p, k
	}
	der, err := x509.CreateCertificate(rand.Reader, p, padre, &k.PublicKey, llavePadre)
	if err != nil {
		return err
	}
	kb, err := x509.MarshalECPrivateKey(k)
	if err != nil {
		return err
	}
	if err := poner(filepath.Join(carpeta, nombre+".key"), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), modoLlave); err != nil {
		return err
	}
	return poner(filepath.Join(carpeta, nombre+".crt"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644)
}

func leerCert(ruta string) (*x509.Certificate, error) {
	b, err := os.ReadFile(ruta)
	if err != nil {
		return nil, err
	}
	p, _ := pem.Decode(b)
	if p == nil {
		return nil, errors.New(ruta + ": no es PEM")
	}
	return x509.ParseCertificate(p.Bytes)
}

func leerLlave(ruta string) (*ecdsa.PrivateKey, error) {
	b, err := os.ReadFile(ruta)
	if err != nil {
		return nil, err
	}
	p, _ := pem.Decode(b)
	if p == nil {
		return nil, errors.New(ruta + ": no es PEM")
	}
	return x509.ParseECPrivateKey(p.Bytes)
}

// poner entero o nada, con su modo: temporal, fsync, rename y fsync de la carpeta (audit 0.3: the keys had no fsync).
func poner(ruta string, b []byte, modo os.FileMode) error { return atomico.Escribir(ruta, b, modo) }

// Respaldo: los días 1 y 15, lo que deja Preparar, en tar.gz cifrado con age para los destinatarios. Se guardan 6 meses.
type Respaldo struct {
	Destino       string
	Destinatarios []string               // llaves públicas age (age1…); sin ninguna no se respalda: nunca en claro
	Preparar      func(dir string) error // pone en dir lo que va (copias consistentes de las bases, por ejemplo)
	Ahora         func() time.Time
	// Taller: a private folder where the plain-text files are prepared (audit 0.3 D2), not next to the copies (a NAS, a USB).
	// Empty: next to the copies, as before.
	Taller string
	// Carpetas also go into the copy, read in place: name inside the copy → folder (audit 0.3 D5). One that doesn't exist is skipped.
	Carpetas map[string]string
	// Dias of the month with a copy; empty: 1 and 15. Besides, a file named Pedir next to the copies asks for one now (audit 0.3).
	Dias []int
	// HoraBuena: whether the clock can be trusted to prune (a clock ahead would delete every copy); nil, always (audit 0.3).
	HoraBuena func() (bool, error)
}

// Pedir: leaving a file with this name next to the copies asks for a copy now; it is removed once done.
const Pedir = "pedir"

// limpiar what a run that died halfway left behind: plain-text folders and half-written copies.
func (r Respaldo) limpiar() error {
	var errs []error
	for _, c := range []string{r.Destino, r.Taller} {
		if c == "" {
			continue
		}
		l, err := os.ReadDir(c)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
		for _, x := range l {
			if strings.HasPrefix(x.Name(), ".preparando-") || strings.HasPrefix(x.Name(), ".nuevo-") {
				errs = append(errs, os.RemoveAll(filepath.Join(c, x.Name())))
			}
		}
	}
	return errors.Join(errs...)
}

var copia = regexp.MustCompile(`^(\d{8})(?:-\d{6})?\.tar\.gz\.age$`) // a copy asked for carries its time

// Correr si toca hoy y no se ha hecho. Dice si hizo una copia.
func (r Respaldo) Correr(ctx context.Context) (bool, error) {
	if err := r.limpiar(); err != nil { // every run, the first one after a restart included
		return false, err
	}
	ahora := r.Ahora()
	final := filepath.Join(r.Destino, ahora.Format("20060102")+".tar.gz.age")
	_, pedida := os.Stat(filepath.Join(r.Destino, Pedir))
	if pedida == nil {
		final = filepath.Join(r.Destino, ahora.Format("20060102-150405")+".tar.gz.age")
	} else {
		dias := r.Dias
		if len(dias) == 0 {
			dias = []int{1, 15}
		}
		if !slices.Contains(dias, ahora.Day()) {
			return false, nil
		}
		if _, err := os.Stat(final); err == nil {
			return false, nil
		}
	}
	var para []age.Recipient
	for _, d := range r.Destinatarios {
		x, err := age.ParseX25519Recipient(d)
		if err != nil {
			return false, fmt.Errorf("destinatario %q: %w", d, err)
		}
		para = append(para, x)
	}
	if len(para) == 0 {
		return false, errors.New("sin destinatarios no se respalda: los datos nunca se copian en claro")
	}
	if err := os.MkdirAll(r.Destino, 0o700); err != nil {
		return false, err
	}
	taller := cmp.Or(r.Taller, r.Destino) // no en /tmp: en el contenedor es un tmpfs chico
	if err := os.MkdirAll(taller, 0o700); err != nil {
		return false, err
	}
	dir, err := os.MkdirTemp(taller, ".preparando-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(dir)
	if err := r.Preparar(dir); err != nil {
		return false, err
	}
	f, err := os.CreateTemp(r.Destino, ".nuevo-")
	if err != nil {
		return false, err
	}
	carpetas := maps.Clone(r.Carpetas)
	if carpetas == nil {
		carpetas = map[string]string{}
	}
	carpetas["."] = dir
	err = cifrar(ctx, f, para, carpetas)
	if err = errors.Join(err, f.Chmod(0o600), f.Sync(), f.Close()); err == nil {
		err = os.Rename(f.Name(), final)
	}
	if err != nil {
		return false, errors.Join(err, os.Remove(f.Name()))
	}
	if pedida == nil {
		if err := os.Remove(filepath.Join(r.Destino, Pedir)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return true, err
		}
	}
	if r.HoraBuena != nil {
		if ok, err := r.HoraBuena(); err != nil || !ok {
			return true, err
		}
	}
	return true, r.podar(ahora)
}

// cifrar every folder (name inside the copy → folder; «.» at the top) into one age-encrypted tar.gz.
func cifrar(ctx context.Context, w io.Writer, para []age.Recipient, carpetas map[string]string) error {
	c, err := age.Encrypt(w, para...)
	if err != nil {
		return err
	}
	z := gzip.NewWriter(c)
	t := tar.NewWriter(z)
	for _, nombre := range slices.Sorted(maps.Keys(carpetas)) {
		if _, e := os.Stat(carpetas[nombre]); errors.Is(e, os.ErrNotExist) {
			continue
		}
		if err = meter(ctx, t, nombre, carpetas[nombre]); err != nil {
			break
		}
	}
	return errors.Join(err, t.Close(), z.Close(), c.Close())
}

func meter(ctx context.Context, t *tar.Writer, nombre, dir string) error {
	return filepath.WalkDir(dir, func(ruta string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || ctx.Err() != nil {
			return errors.Join(err, ctx.Err())
		}
		i, err := d.Info()
		if err != nil || !i.Mode().IsRegular() {
			return err
		}
		n, _ := filepath.Rel(dir, ruta)
		n = filepath.ToSlash(filepath.Join(nombre, n))
		if err := t.WriteHeader(&tar.Header{Name: n, Mode: 0o600, Size: i.Size(), ModTime: i.ModTime()}); err != nil {
			return err
		}
		a, err := os.Open(ruta)
		if err != nil {
			return err
		}
		defer a.Close()
		_, err = io.Copy(t, a)
		return err
	})
}

// podar las copias propias de más de 6 meses; lo ajeno no se toca.
func (r Respaldo) podar(ahora time.Time) error {
	l, err := os.ReadDir(r.Destino)
	if err != nil {
		return err
	}
	corte := ahora.AddDate(0, 0, -diasCopias).Format("20060102")
	var errs []error
	for _, e := range l {
		if m := copia.FindStringSubmatch(e.Name()); m != nil && m[1] < corte {
			errs = append(errs, os.Remove(filepath.Join(r.Destino, e.Name())))
		}
	}
	return errors.Join(errs...)
}
