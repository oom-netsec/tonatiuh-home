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

// 0.2: los secretos de los bloques de lectura, que manda el núcleo. Cifrados (AES-256-GCM) en el almacén; la llave va en su propio
// archivo para que una copia del almacén sin ella no los enseñe.
// Decidido para 0.2: la llave va en el mismo almacén (y en el respaldo, para que restaurar funcione); no protege de quien lee el disco entero.
const (
	SavedFile = "conectores-secretos"
	KeyFile   = "conectores-secretos.llave"
)

var saving sync.Mutex // un cambio a la vez (leer, mezclar, escribir)

// Guardados en esa carpeta (el almacén).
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
		err = errors.New("la llave de los secretos no mide 32 bytes")
	}
	return k, err
}

func write600(rpath string, d []byte) error { return atomic.Write(rpath, d, 0o600) } // all or nothing (audit 0.3 E2)

// leer lo guardado: nombre → valor; nil, quitado (tapa al del archivo de secretos de antes).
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
		return nil, errors.New("los secretos guardados están cortados")
	}
	d, err := gcm.Open(nil, c[:gcm.NonceSize()], c[gcm.NonceSize():], []byte(SavedFile))
	if err != nil {
		return nil, errors.New("los secretos guardados no se pueden descifrar con su llave")
	}
	r := map[string]*string{}
	return r, json.Unmarshal(d, &r)
}

// Cambiar: un texto pone, nil quita; lo que no viene se queda.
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

// Juntar los del archivo de secretos (de la instalación o de antes de 0.2) con los guardados encima.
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
