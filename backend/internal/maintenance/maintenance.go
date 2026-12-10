// Package maintenance holds the tasks the host used to do with its units and that now run inside the core (0.1): the agents'
// MQTT certificate and the encrypted copy of the data.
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
	before       = 30 * 24 * time.Hour // it is renewed when less than this is left
	archivesDays = 183
)

// CertMQTT: the agents' broker's own CA and the server certificate. The CA doesn't change: the agents store it once.
type CertMQTT struct {
	Folder string // ca.crt, ca.key, server.crt and server.key; mosquitto mounts it and reloads on change
	Names  []string
	IPs    []string
	Now    func() time.Time
}

// Review creates whatever is missing and renews the server's certificate 30 days before it expires. Says whether it wrote anything.
func (m CertMQTT) Review() (bool, error) {
	now := m.Now()
	ca, key, did, err := m.ca(now)
	if err != nil {
		return false, err
	}
	if !did {
		if c, err := readCert(filepath.Join(m.Folder, "server.crt")); err == nil && c.NotAfter.Sub(now) > before && c.CheckSignatureFrom(ca) == nil {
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
	return true, emit(m.Folder, "server", template, ca, key, 0o640) // mosquitto reads it, through its group
}

// ca: the existing one, or a new one if there is none.
func (m CertMQTT) ca(now time.Time) (*x509.Certificate, *ecdsa.PrivateKey, bool, error) {
	c, err1 := readCert(filepath.Join(m.Folder, "ca.crt"))
	k, err2 := readKey(filepath.Join(m.Folder, "ca.key"))
	if err1 == nil && err2 == nil {
		return c, k, false, nil
	}
	if !errors.Is(err1, fs.ErrNotExist) || !errors.Is(err2, fs.ErrNotExist) {
		return nil, nil, false, fmt.Errorf("the MQTT CA is half written or damaged; it is not replaced automatically: %w", errors.Join(err1, err2))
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

// emit name.key and name.crt; without a parent, it signs itself. The key first: the new certificate never ends up with the old key.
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
		return nil, errors.New(rpath + ": not PEM")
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
		return nil, errors.New(rpath + ": not PEM")
	}
	return x509.ParseECPrivateKey(p.Bytes)
}

// set: whole or nothing, with its mode: temporary file, fsync, rename and fsync of the folder (audit 0.3: the keys had no fsync).
func set(rpath string, b []byte, mode os.FileMode) error { return atomic.Write(rpath, b, mode) }

// Backup: on days 1 and 15, what Prepare leaves, in a tar.gz encrypted with age for the recipients. Kept for 6 months.
type Backup struct {
	Destination string
	Recipients  []string               // age public keys (age1…); without any there is no backup: never in plain text
	Prepare     func(dir string) error // puts in dir what goes (consistent copies of the databases, for example)
	Now         func() time.Time
	// Workshop: a private folder where the plain-text files are prepared (audit 0.3 D2), not next to the copies (a NAS, a USB).
	// Empty: next to the copies, as before.
	Workshop string
	// Folders also go into the copy, read in place: name inside the copy → folder (audit 0.3 D5). One that doesn't exist is skipped.
	Folders map[string]string
	// Days of the month with a copy; empty: 1 and 15. Besides, a file named Request next to the copies asks for one now (audit 0.3).
	Days []int
	// GoodHour: whether the clock can be trusted to prune (a clock ahead would delete every copy); nil, always (audit 0.3).
	GoodHour func() (bool, error)
}

// Request: leaving a file with this name next to the copies asks for a copy now; it is removed once done.
const Request = "request"

// clean removes what a run that died halfway left behind: plain-text folders and half-written copies.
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
			// .preparando- and .nuevo- are what 0.3 left: a run that died before the upgrade must not leave plain text behind either
			if n := x.Name(); slices.ContainsFunc([]string{".preparing-", ".new-", ".preparando-", ".nuevo-"}, func(p string) bool { return strings.HasPrefix(n, p) }) {
				errs = append(errs, os.RemoveAll(filepath.Join(c, x.Name())))
			}
		}
	}
	return errors.Join(errs...)
}

var archive = regexp.MustCompile(`^(\d{8})(?:-\d{6})?\.tar\.gz\.age$`) // a copy asked for carries its time

// Run runs if today is due and it hasn't been done. Says whether it made a copy.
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
	var para []age.Recipient
	for _, d := range r.Recipients {
		x, err := age.ParseX25519Recipient(d)
		if err != nil {
			return false, fmt.Errorf("recipient %q: %w", d, err)
		}
		para = append(para, x)
	}
	if len(para) == 0 {
		return false, errors.New("without recipients there is no backup: the data is never copied in plain text")
	}
	if err := os.MkdirAll(r.Destination, 0o700); err != nil {
		return false, err
	}
	workshop := cmp.Or(r.Workshop, r.Destination) // not in /tmp: in the container it is a small tmpfs
	if err := os.MkdirAll(workshop, 0o700); err != nil {
		return false, err
	}
	dir, err := os.MkdirTemp(workshop, ".preparing-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(dir)
	if err := r.Prepare(dir); err != nil {
		return false, err
	}
	f, err := os.CreateTemp(r.Destination, ".new-")
	if err != nil {
		return false, err
	}
	folders := maps.Clone(r.Folders)
	if folders == nil {
		folders = map[string]string{}
	}
	folders["."] = dir
	err = encrypt(ctx, f, para, folders)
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

// encrypt every folder (name inside the copy → folder; «.» at the top) into one age-encrypted tar.gz.
func encrypt(ctx context.Context, w io.Writer, para []age.Recipient, folders map[string]string) error {
	c, err := age.Encrypt(w, para...)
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

// prune the own copies older than 6 months; what isn't ours is not touched.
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
