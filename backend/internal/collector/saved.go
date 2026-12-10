package collector

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"tonatiuh/backend/internal/atomic"
	"tonatiuh/backend/internal/logging"
)

// 0.2: the secrets of the reading blocks, sent by the core. Encrypted (AES-256-GCM) in the store; the key goes in its own
// file so that a copy of the store without it does not reveal them.
// Decided for 0.2: the key goes in the same store (and in the backup, so that restoring works); it does not protect against someone who reads the whole disk.
const (
	SavedFile = "connector-secrets"
	KeyFile   = "connector-secrets.key"
)

var saving sync.Mutex // one change at a time (read, merge, write)

// Saved secrets in that folder (the store).
type Saved struct{ Folder string }

func (g Saved) key(create bool) ([]byte, error) {
	r := filepath.Join(g.Folder, KeyFile)
	k, err := os.ReadFile(r)
	if errors.Is(err, os.ErrNotExist) && create {
		k = make([]byte, 32)
		_, _ = rand.Read(k)
		err = write600(r, k)
	}
	if err == nil && len(k) != 32 {
		err = errors.New("the secrets key is not 32 bytes long")
	}
	return k, err
}

func write600(rpath string, d []byte) error { return atomic.Write(rpath, d, 0o600) } // all or nothing (audit 0.3 E2)

// read what is saved: name → value; nil, removed (it hides the one in the old secrets file).
func (g Saved) read() (map[string]*string, error) {
	c, err := os.ReadFile(filepath.Join(g.Folder, SavedFile))
	if errors.Is(err, os.ErrNotExist) {
		return map[string]*string{}, nil
	}
	if err != nil {
		return nil, err
	}
	k, err := g.key(false)
	if err != nil {
		return nil, err
	}
	a, _ := aes.NewCipher(k)
	gcm, _ := cipher.NewGCM(a)
	if len(c) < gcm.NonceSize() {
		return nil, errors.New("the saved secrets are truncated")
	}
	d, err := gcm.Open(nil, c[:gcm.NonceSize()], c[gcm.NonceSize():], []byte(SavedFile))
	if err != nil {
		return nil, errors.New("the saved secrets can't be decrypted with their key")
	}
	r := map[string]*string{}
	return r, json.Unmarshal(d, &r)
}

// Change: a text sets, nil removes; what is not given stays.
func (g Saved) Change(c map[string]*string) error {
	saving.Lock()
	defer saving.Unlock()
	r, err := g.read()
	if err != nil {
		return err
	}
	for n, v := range c {
		r[n] = v
	}
	k, err := g.key(true)
	if err != nil {
		return err
	}
	d, _ := json.Marshal(r)
	a, _ := aes.NewCipher(k)
	gcm, _ := cipher.NewGCM(a)
	nonce := make([]byte, gcm.NonceSize())
	_, _ = rand.Read(nonce)
	return write600(filepath.Join(g.Folder, SavedFile), gcm.Seal(nonce, nonce, d, []byte(SavedFile)))
}

// Merge the secrets file's ones (from the installation or from before 0.2) with the saved ones on top.
func (g Saved) Merge(file map[string]logging.Secret) (map[string]logging.Secret, error) {
	r := make(map[string]logging.Secret, len(file))
	for n, v := range file {
		r[n] = v
	}
	x, err := g.read()
	if err != nil {
		return nil, err
	}
	for n, v := range x {
		if v == nil {
			delete(r, n)
		} else {
			r[n] = logging.Secret(*v)
		}
	}
	return r, nil
}
