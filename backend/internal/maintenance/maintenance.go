// Package mantenimiento son las tareas que antes hacía el host con sus unidades y ahora corren dentro del núcleo (0.1): el certificado
// del MQTT de los agentes y la copia cifrada de los datos.
package maintenance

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
	"tonatiuh/backend/internal/atomic"

	"filippo.io/age"
)

const (
	caLife       = 20 * 365 * 24 * time.Hour
	serverLife   = 397 * 24 * time.Hour
	before       = 30 * 24 * time.Hour // se renueva cuando falta menos que esto
	archivesDays = 183
)

// CertMQTT: la CA propia del broker de los agentes y el certificado del servidor. La CA no cambia: los agentes la guardan una vez.
type CertMQTT struct {
	Folder string // ca.crt, ca.key, servidor.crt y servidor.key; mosquitto la monta y recarga al cambiar
	Names  []string
	IPs    []string
	Now    func() time.Time
}

// Revisar crea lo que falte y renueva el del servidor 30 días antes de vencer. Dice si escribió algo.
func (m CertMQTT) Review() (bool, error) {
	now := m.Now()
	ca, key, did, err := m.ca(now)
	if err != nil {
		return false, err
	}
	if !did {
		if c, err := readCert(filepath.Join(m.Folder, "servidor.crt")); err == nil && c.NotAfter.Sub(now) > before && c.CheckSignatureFrom(ca) == nil {
			return false, nil
		}
	}
	template := &x509.Certificate{Subject: pkix.Name{CommonName: "Tonatiuh MQTT"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(serverLife),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, DNSNames: m.Names}
	for _, ip := range m.IPs {
		if x := net.ParseIP(ip); x != nil {
			template.IPAddresses = append(template.IPAddresses, x)
		}
	}
	return true, emit(m.Folder, "servidor", template, ca, key, 0o640) // la lee mosquitto, por grupo
}

// ca: la que hay, o una nueva si no hay.
func (m CertMQTT) ca(now time.Time) (*x509.Certificate, *ecdsa.PrivateKey, bool, error) {
	c, err1 := readCert(filepath.Join(m.Folder, "ca.crt"))
	k, err2 := readKey(filepath.Join(m.Folder, "ca.key"))
	if err1 == nil && err2 == nil {
		return c, k, false, nil
	}
	if !errors.Is(err1, fs.ErrNotExist) || !errors.Is(err2, fs.ErrNotExist) {
		return nil, nil, false, fmt.Errorf("la CA del MQTT está a medias o dañada; no se reemplaza sola: %w", errors.Join(err1, err2))
	}
	p := &x509.Certificate{Subject: pkix.Name{CommonName: "Tonatiuh CA MQTT"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(caLife),
		IsCA: true, BasicConstraintsValid: true, MaxPathLenZero: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign}
	if err := emit(m.Folder, "ca", p, nil, nil, 0o600); err != nil {
		return nil, nil, false, err
	}
	c, err1 = readCert(filepath.Join(m.Folder, "ca.crt"))
	k, err2 = readKey(filepath.Join(m.Folder, "ca.key"))
	return c, k, true, errors.Join(err1, err2)
}

// emitir nombre.key y nombre.crt; sin padre, se firma a sí mismo. La llave primero: el certificado nuevo nunca queda con la vieja.
func emit(folder, name string, p, parent *x509.Certificate, parentKey *ecdsa.PrivateKey, keyMode os.FileMode) error {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	if p.SerialNumber, err = rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127)); err != nil {
		return err
	}
	if parent == nil {
		parent, parentKey = p, k
	}
	right, err := x509.CreateCertificate(rand.Reader, p, parent, &k.PublicKey, parentKey)
	if err != nil {
		return err
	}
	kb, err := x509.MarshalECPrivateKey(k)
	if err != nil {
		return err
	}
	if err := set(filepath.Join(folder, name+".key"), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), keyMode); err != nil {
		return err
	}
	return set(filepath.Join(folder, name+".crt"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: right}), 0o644)
}

func readCert(rpath string) (*x509.Certificate, error) {
	b, err := os.ReadFile(rpath)
	if err != nil {
		return nil, err
	}
	p, _ := pem.Decode(b)
	if p == nil {
		return nil, errors.New(rpath + ": no es PEM")
	}
	return x509.ParseCertificate(p.Bytes)
}

func readKey(rpath string) (*ecdsa.PrivateKey, error) {
	b, err := os.ReadFile(rpath)
	if err != nil {
		return nil, err
	}
	p, _ := pem.Decode(b)
	if p == nil {
		return nil, errors.New(rpath + ": no es PEM")
	}
	return x509.ParseECPrivateKey(p.Bytes)
}

// poner entero o nada, con su modo: temporal, fsync, rename y fsync de la carpeta (audit 0.3: the keys had no fsync).
func set(rpath string, b []byte, mode os.FileMode) error { return atomic.Write(rpath, b, mode) }

// Respaldo: los días 1 y 15, lo que deja Preparar, en tar.gz cifrado con age para los destinatarios. Se guardan 6 meses.
type Backup struct {
	Destination string
	Recipients  []string               // llaves públicas age (age1…); sin ninguna no se respalda: nunca en claro
	Prepare     func(dir string) error // pone en dir lo que va (copias consistentes de las bases, por ejemplo)
	Now         func() time.Time
	// Taller: a private folder where the plain-text files are prepared (audit 0.3 D2), not next to the copies (a NAS, a USB).
	// Empty: next to the copies, as before.
	Workshop string
	// Carpetas also go into the copy, read in place: name inside the copy → folder (audit 0.3 D5). One that doesn't exist is skipped.
	Folders map[string]string
	// Dias of the month with a copy; empty: 1 and 15. Besides, a file named Pedir next to the copies asks for one now (audit 0.3).
	Days []int
	// HoraBuena: whether the clock can be trusted to prune (a clock ahead would delete every copy); nil, always (audit 0.3).
	GoodHour func() (bool, error)
}

// Pedir: leaving a file with this name next to the copies asks for a copy now; it is removed once done.
const Request = "pedir"

// limpiar what a run that died halfway left behind: plain-text folders and half-written copies.
func (r Backup) clean() error {
	var errs []error
	for _, c := range []string{r.Destination, r.Workshop} {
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

var archive = regexp.MustCompile(`^(\d{8})(?:-\d{6})?\.tar\.gz\.age$`) // a copy asked for carries its time

// Correr si toca hoy y no se ha hecho. Dice si hizo una copia.
func (r Backup) Run(ctx context.Context) (bool, error) {
	if err := r.clean(); err != nil { // every run, the first one after a restart included
		return false, err
	}
	now := r.Now()
	final := filepath.Join(r.Destination, now.Format("20060102")+".tar.gz.age")
	_, requested := os.Stat(filepath.Join(r.Destination, Request))
	if requested == nil {
		final = filepath.Join(r.Destination, now.Format("20060102-150405")+".tar.gz.age")
	} else {
		days := r.Days
		if len(days) == 0 {
			days = []int{1, 15}
		}
		if !slices.Contains(days, now.Day()) {
			return false, nil
		}
		if _, err := os.Stat(final); err == nil {
			return false, nil
		}
	}
	var forTo []age.Recipient
	for _, d := range r.Recipients {
		x, err := age.ParseX25519Recipient(d)
		if err != nil {
			return false, fmt.Errorf("destinatario %q: %w", d, err)
		}
		forTo = append(forTo, x)
	}
	if len(forTo) == 0 {
		return false, errors.New("sin destinatarios no se respalda: los datos nunca se copian en claro")
	}
	if err := os.MkdirAll(r.Destination, 0o700); err != nil {
		return false, err
	}
	workshop := cmp.Or(r.Workshop, r.Destination) // no en /tmp: en el contenedor es un tmpfs chico
	if err := os.MkdirAll(workshop, 0o700); err != nil {
		return false, err
	}
	dir, err := os.MkdirTemp(workshop, ".preparando-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(dir)
	if err := r.Prepare(dir); err != nil {
		return false, err
	}
	f, err := os.CreateTemp(r.Destination, ".nuevo-")
	if err != nil {
		return false, err
	}
	folders := maps.Clone(r.Folders)
	if folders == nil {
		folders = map[string]string{}
	}
	folders["."] = dir
	err = encrypt(ctx, f, forTo, folders)
	if err = errors.Join(err, f.Chmod(0o600), f.Sync(), f.Close()); err == nil {
		err = os.Rename(f.Name(), final)
	}
	if err != nil {
		return false, errors.Join(err, os.Remove(f.Name()))
	}
	if requested == nil {
		if err := os.Remove(filepath.Join(r.Destination, Request)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return true, err
		}
	}
	if r.GoodHour != nil {
		if ok, err := r.GoodHour(); err != nil || !ok {
			return true, err
		}
	}
	return true, r.prune(now)
}

// cifrar every folder (name inside the copy → folder; «.» at the top) into one age-encrypted tar.gz.
func encrypt(ctx context.Context, w io.Writer, forTo []age.Recipient, folders map[string]string) error {
	c, err := age.Encrypt(w, forTo...)
	if err != nil {
		return err
	}
	z := gzip.NewWriter(c)
	t := tar.NewWriter(z)
	for _, name := range slices.Sorted(maps.Keys(folders)) {
		if _, e := os.Stat(folders[name]); errors.Is(e, os.ErrNotExist) {
			continue
		}
		if err = put(ctx, t, name, folders[name]); err != nil {
			break
		}
	}
	return errors.Join(err, t.Close(), z.Close(), c.Close())
}

func put(ctx context.Context, t *tar.Writer, name, dir string) error {
	return filepath.WalkDir(dir, func(rpath string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || ctx.Err() != nil {
			return errors.Join(err, ctx.Err())
		}
		i, err := d.Info()
		if err != nil || !i.Mode().IsRegular() {
			return err
		}
		n, _ := filepath.Rel(dir, rpath)
		n = filepath.ToSlash(filepath.Join(name, n))
		if err := t.WriteHeader(&tar.Header{Name: n, Mode: 0o600, Size: i.Size(), ModTime: i.ModTime()}); err != nil {
			return err
		}
		a, err := os.Open(rpath)
		if err != nil {
			return err
		}
		defer a.Close()
		_, err = io.Copy(t, a)
		return err
	})
}

// podar las copias propias de más de 6 meses; lo ajeno no se toca.
func (r Backup) prune(now time.Time) error {
	l, err := os.ReadDir(r.Destination)
	if err != nil {
		return err
	}
	cut := now.AddDate(0, 0, -archivesDays).Format("20060102")
	var errs []error
	for _, e := range l {
		if m := archive.FindStringSubmatch(e.Name()); m != nil && m[1] < cut {
			errs = append(errs, os.Remove(filepath.Join(r.Destination, e.Name())))
		}
	}
	return errors.Join(errs...)
}
