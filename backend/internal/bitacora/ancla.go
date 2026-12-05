package bitacora

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"tonatiuh/backend/internal/base"
)

// Punta de la cadena: un renglón y su hash.
type Punta struct {
	N    int64  `json:"n"`
	Hash string `json:"hash"`
}

// ancla vive en un archivo aparte de la base. Antes de confirmar un renglón se escribe como pendiente; después, como confirmado:
// si se va la luz en medio, la punta es una de las dos. Cualquier otra cosa es un corte o un renglón metido.
type ancla struct {
	Punta
	Pendiente *Punta `json:"pendiente,omitempty"`
}

func (a ancla) acepta(p Punta) bool {
	return a.Punta == p || a.Pendiente != nil && *a.Pendiente == p
}

func (l *Bitacora) leerAncla() (a ancla, hay bool, err error) {
	d, err := os.ReadFile(l.ancla)
	if errors.Is(err, os.ErrNotExist) {
		return a, false, nil
	}
	if err == nil {
		err = json.Unmarshal(d, &a)
	}
	if err != nil {
		return a, false, fmt.Errorf("ancla de la bitácora: %w", err)
	}
	return a, true, nil
}

func (l *Bitacora) guardarAncla(a ancla) error {
	d, err := json.Marshal(a)
	if err != nil {
		return err
	}
	return escribir(l.ancla, d)
}

func escribir(ruta string, d []byte) error {
	f, err := os.CreateTemp(filepath.Dir(ruta), ".ancla-") // 600
	if err != nil {
		return err
	}
	_, err = f.Write(d)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	return os.Rename(f.Name(), ruta)
}

// anclar el renglón que se está por confirmar. Si la punta de la base no es la anclada, alguien la tocó: el ancla se queda donde
// estaba, como evidencia, y el verificador falla; se sigue anotando.
func (l *Bitacora) anclar(tx base.Consultor, previa, nueva Punta) error {
	if l.ancla == "" {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	a, hay, err := l.leerAncla()
	if err != nil {
		return err
	}
	if !hay && previa.N > 0 || hay && !a.acepta(previa) {
		return nil
	}
	firme := previa
	if l.misma(tx, previa) { // segundo asiento del mismo cambio: lo confirmado sigue siendo lo de antes
		firme = a.Punta
	}
	if err := l.guardarAncla(ancla{Punta: firme, Pendiente: &nueva}); err != nil {
		return err // sin ancla no hay asiento, y sin asiento no hay cambio
	}
	if c, es := tx.(interface{ AlConfirmar(func()) }); es {
		c.AlConfirmar(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			if b, hay, err := l.leerAncla(); err == nil && hay && b.Pendiente != nil && *b.Pendiente == nueva {
				_ = l.guardarAncla(ancla{Punta: nueva}) // si falla, la pendiente sigue valiendo
			}
		})
	}
	return nil
}

// misma: el renglón previo lo escribió esta misma transacción (dos asientos en un cambio).
func (l *Bitacora) misma(tx base.Consultor, p Punta) bool {
	m, es := tx.(interface{ Dato(string) any })
	return es && m.Dato("punta") == p
}

func (l *Bitacora) recordar(tx base.Consultor, p Punta) {
	if m, es := tx.(interface{ PonerDato(string, any) }); es {
		m.PonerDato("punta", p)
	}
}

// Reanclar es para el operador, después de restaurar una copia: acepta la punta de hoy si la cadena está entera y el ancla que hay
// es parte de ella (la copia trae un ancla más vieja). Deja rastro.
func (l *Bitacora) Reanclar(ctx context.Context, motivo string) error {
	err := l.b.Tx(ctx, func(tx base.Consultor) error {
		l.mu.Lock()
		defer l.mu.Unlock()
		a, hay, err := l.leerAncla()
		if err != nil {
			return err
		}
		c := cadena{conocida: a.Punta}
		if err := recorrer(ctx, tx, "ORDER BY n", nil, c.paso); err != nil {
			return err
		}
		if c.falla != nil || hay && !c.vista {
			return errors.New("la cadena no está entera, o no contiene lo que ya estaba anclado: no se reancla")
		}
		return l.guardarAncla(ancla{Punta: c.punta})
	})
	if err != nil {
		return err
	}
	return l.Asentar(ctx, Asiento{Quien: "la consola", Desde: "127.0.0.1", Que: "reanclar bitácora", OK: true, Detalle: motivo})
}

// cadena recorre renglones y anota la primera falla.
type cadena struct {
	punta, conocida Punta
	vista           bool // pasó por la conocida, con su mismo hash
	renglones       int64
	falla           *int64
}

func (c *cadena) mal(n int64) {
	if c.falla == nil {
		c.falla = &n
	}
}

func (c *cadena) paso(a Asiento) error {
	c.renglones++
	if c.conocida.N == 0 {
		c.vista = true
	}
	if a.N != c.punta.N+1 {
		c.mal(c.punta.N + 1)
	}
	if a.Hash != encadenar(c.punta.Hash, a) {
		c.mal(a.N)
	}
	c.punta = Punta{a.N, a.Hash}
	if a.N == c.conocida.N {
		if c.vista = a.Hash == c.conocida.Hash; !c.vista {
			c.mal(a.N)
		}
	}
	return nil
}

// VerificarExportada revisa, en otra máquina y sin la base, lo que da «exportar»: que la cadena esté entera y que contenga lo último
// que esa máquina ya había visto. Devuelve la punta para guardarla allá: así nadie en el servidor puede cortar ni rehacer lo ya visto.
func VerificarExportada(r io.Reader, conocida Punta) (Verificacion, Punta, error) {
	c := cadena{conocida: conocida, vista: conocida.N == 0}
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 64<<10), 16<<20)
	for s.Scan() {
		var a Asiento
		if err := json.Unmarshal(s.Bytes(), &a); err != nil {
			return Verificacion{}, Punta{}, fmt.Errorf("renglón %d ilegible", c.renglones+1)
		}
		_ = c.paso(a)
	}
	if err := s.Err(); err != nil {
		return Verificacion{}, Punta{}, err
	}
	if !c.vista {
		c.mal(c.punta.N + 1) // recortaron lo que ya se había visto
	}
	return Verificacion{Integra: c.falla == nil, Renglones: c.renglones, PrimeraFalla: c.falla}, c.punta, nil
}

// VerificarArchivo hace lo mismo con archivos: la exportación, y dónde recuerda esta máquina la última punta vista.
func VerificarArchivo(exportada, recuerdo string) (Verificacion, error) {
	var p Punta
	d, err := os.ReadFile(recuerdo)
	if err == nil {
		err = json.Unmarshal(d, &p)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Verificacion{}, err
	}
	f, err := os.Open(exportada)
	if err != nil {
		return Verificacion{}, err
	}
	defer f.Close()
	v, punta, err := VerificarExportada(f, p)
	if err != nil || !v.Integra {
		return v, err
	}
	if d, err = json.Marshal(punta); err != nil {
		return v, err
	}
	return v, escribir(recuerdo, d)
}
