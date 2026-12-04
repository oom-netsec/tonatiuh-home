package respaldos

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/informes"
	"tonatiuh/backend/internal/linea"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/tareas"
	"tonatiuh/backend/internal/textos"
)

const (
	maximo     = 1 << 20
	Meses      = 6                // lo que se guarda un respaldo
	topeLeer   = 90 * time.Second // la copia del switch tarda a lo más 70
	cadaSemana = 7 * 24 * time.Hour
	reintento  = 24 * time.Hour  // el primero; cada falla seguida espera el doble, hasta una semana
	fresco     = 2 * time.Minute // «ahora» y «arranque» se comparten entre quienes miran: no se le pide al equipo a cada rato
)

// Equipo que se respalda.
type Equipo struct{ ID, Nombre string }

// Equipos: los dos que se respaldan solos y los que se suben a mano.
var Equipos = []Equipo{{"switch", "Switch 3560-CX"}, {"ewc", "EWC (Wi-Fi Cisco)"}, {"modem", "Módem Proveedor"}, {"tplink", "TP-Link del estudio"}, {"dvr", "DVR de cámaras"}, {"otro", "Otro equipo"}}

var claveNombre = map[string]string{"switch": "respaldo.equipo.switch", "ewc": "respaldo.equipo.ewc", "modem": "respaldo.equipo.modem", "tplink": "respaldo.equipo.tplink", "dvr": "respaldo.equipo.dvr", "otro": "respaldo.equipo.otro"}

var tipoDe = map[string]string{"switch": "texto", "ewc": "json"}

var extension = map[string]string{"texto": ".cfg", "json": ".json", "binario": ".bin"}

// Fuente da la configuración de un equipo ahora.
type Fuente func(context.Context) ([]byte, error)

// Respaldo guardado.
type Respaldo struct {
	Equipo, ID, Tipo, Origen string
	Bytes                    int
	Tomado                   time.Time
	archivo, suma            string
}

// DeEquipo agrupa los de uno.
type DeEquipo struct {
	Equipo
	Automatico, Arranque bool
	EnVivo               *bool  // hoy se puede leer lo que corre; nulo: no se sabe, o se sube a mano
	EnVivoNo             string // y si no, por qué
	Textos               textos.Textos
	Respaldos            []Respaldo
}

type guardado struct {
	d []byte
	t time.Time
}

// Respaldos en disco (carpetas 700, archivos 600) con su lista en la base.
type Respaldos struct {
	carpeta  string
	b        *base.Base
	bit      *bitacora.Bitacora
	ahora    func() time.Time
	log      *slog.Logger
	fuentes  map[string]Fuente                      // lo que corre
	arranque map[string]Fuente                      // lo que hay en el arranque
	Listo    map[string]func(context.Context) error // por equipo: si hoy se le puede pedir la configuración (opcional)
	// Los demás switches con escritura (1.12, opcional): se respaldan como el principal, por su clave.
	Otros       func() []string
	DeOtro      func(clave, cual string) Fuente // cual: ordenes.Corriendo u ordenes.Arranque
	NombreOtro  func(clave string) string
	ListoOtro   func(ctx context.Context, clave string) error
	Guardado    func(equipo string)               // opcional: hay uno nuevo
	Ocupado     func(equipo string) (bool, int64) // opcional: algo lo está cambiando, y cuántas veces van: lo leído entre medio es a medias
	Tareas      *tareas.Registro                  // opcional: donde se ve mientras se le pide a un equipo
	sinIntentar sync.Map                          // equipo → por qué no se puede leer en vivo; "" = sí se puede; sin él, no se sabe
	tapa        tapador
	mu          sync.Mutex // uno a la vez
	muVuelo     sync.Mutex // protege lo leído y las lecturas en curso; nunca se tiene mientras se pide
	vuelos      map[string]*vuelo
	leidos      map[string]guardado
	olvidos     int                       // cuántas veces se olvidó lo leído
	partidos    map[string][]linea.Bloque // lo que cambió entre dos guardados
	turno       chan struct{}             // una comparación a la vez
}

// Nuevos respaldos.
func Nuevos(carpeta string, b *base.Base, bit *bitacora.Bitacora, ahora func() time.Time, log *slog.Logger, fuentes, arranque map[string]Fuente) *Respaldos {
	return &Respaldos{carpeta: carpeta, b: b, bit: bit, ahora: ahora, log: log, fuentes: fuentes, arranque: arranque, tapa: nuevoTapador(), leidos: map[string]guardado{}, vuelos: map[string]*vuelo{}, partidos: map[string][]linea.Bloque{}, turno: make(chan struct{}, 1)}
}

func (r *Respaldos) conocido(equipo string) error {
	if !slices.ContainsFunc(r.equipos(), func(e Equipo) bool { return e.ID == equipo }) {
		return fallo.NoExiste("Ese equipo no se respalda").T("error.respaldo.equipo")
	}
	return nil
}

// esOtro: es otro switch con escritura (1.12).
func (r *Respaldos) esOtro(equipo string) bool {
	return r.Otros != nil && !slices.ContainsFunc(Equipos, func(e Equipo) bool { return e.ID == equipo }) && slices.Contains(r.Otros(), equipo)
}

// equipos: los de siempre y los demás switches con escritura, por su clave.
func (r *Respaldos) equipos() []Equipo {
	l := slices.Clone(Equipos)
	if r.Otros != nil {
		for _, c := range r.Otros() {
			if !slices.ContainsFunc(l, func(e Equipo) bool { return e.ID == c }) {
				n := c
				if r.NombreOtro != nil {
					n = r.NombreOtro(c)
				}
				l = append(l, Equipo{c, n})
			}
		}
	}
	return l
}

func (r *Respaldos) fuente(equipo string) Fuente {
	if f := r.fuentes[equipo]; f != nil || !r.esOtro(equipo) || r.DeOtro == nil {
		return f
	}
	return r.DeOtro(equipo, ordenes.Corriendo)
}

func (r *Respaldos) deArranque(equipo string) Fuente {
	if f := r.arranque[equipo]; f != nil || !r.esOtro(equipo) || r.DeOtro == nil {
		return f
	}
	return r.DeOtro(equipo, ordenes.Arranque)
}

func (r *Respaldos) tipo(equipo string) string {
	if r.esOtro(equipo) {
		return "texto"
	}
	return tipoDe[equipo]
}

func (r *Respaldos) completa(equipo string, d []byte) bool {
	if r.esOtro(equipo) {
		equipo = "switch"
	}
	return completa(equipo, d)
}

func (r *Respaldos) listo(equipo string) func(context.Context) error {
	if f := r.Listo[equipo]; f != nil || !r.esOtro(equipo) || r.ListoOtro == nil {
		return f
	}
	return func(ctx context.Context) error { return r.ListoOtro(ctx, equipo) }
}

func (r *Respaldos) nombreT(equipo string) textos.Texto {
	if k := claveNombre[equipo]; k != "" {
		return textos.T(k)
	}
	n := equipo
	if r.NombreOtro != nil {
		n = r.NombreOtro(equipo)
	}
	return textos.T("respaldo.equipo.otro_switch", "nombre", n)
}

func completa(equipo string, d []byte) bool {
	if equipo == "switch" { // IOS siempre cierra con «end»
		return bytes.Contains(d, []byte("hostname ")) && bytes.HasSuffix(bytes.TrimSpace(bytes.ReplaceAll(d, []byte("\r"), nil)), []byte("\nend"))
	}
	var m map[string]map[string]any
	return json.Unmarshal(d, &m) == nil && len(m["Cisco-IOS-XE-native:native"]) > 0
}

const columnas = "equipo, id, archivo, tipo, bytes, tomado, origen, suma"

func leerFilas(ctx context.Context, c base.Consultor, donde string, a ...any) ([]Respaldo, error) {
	f, err := c.QueryContext(ctx, "SELECT "+columnas+" FROM respaldos "+donde, a...)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := []Respaldo{}
	for f.Next() {
		var x Respaldo
		var t int64
		if err := f.Scan(&x.Equipo, &x.ID, &x.archivo, &x.Tipo, &x.Bytes, &t, &x.Origen, &x.suma); err != nil {
			return nil, err
		}
		x.Tomado = time.Unix(t, 0).UTC()
		r = append(r, x)
	}
	return r, f.Err()
}

// Lista de todos, por equipo, del más nuevo al más viejo.
func (r *Respaldos) Lista(ctx context.Context) ([]DeEquipo, error) {
	todos, err := leerFilas(ctx, r.b.Lee(), "ORDER BY id DESC")
	if err != nil {
		return nil, err
	}
	l := []DeEquipo{}
	for _, e := range r.equipos() {
		x := DeEquipo{Equipo: e, Automatico: r.fuente(e.ID) != nil, Arranque: r.deArranque(e.ID) != nil, Respaldos: []Respaldo{}}
		x.Textos = textos.Textos{"nombre": r.nombreT(e.ID)}
		if x.Automatico {
			si := true
			if r.listo(e.ID) == nil {
				x.EnVivo = &si
			} else if m, hay := r.sinIntentar.Load(e.ID); hay {
				x.EnVivoNo = m.(string)
				if si = x.EnVivoNo == ""; !si {
					x.Textos = x.Textos.Con("enVivoNo", textos.T("error.switch.sin_tftp"))
				}
				x.EnVivo = &si
			}
		}
		for _, y := range todos {
			if y.Equipo == e.ID {
				x.Respaldos = append(x.Respaldos, y)
			}
		}
		l = append(l, x)
	}
	return l, nil
}

func (r *Respaldos) uno(ctx context.Context, equipo, id string) (Respaldo, error) {
	if err := r.conocido(equipo); err != nil {
		return Respaldo{}, err
	}
	l, err := leerFilas(ctx, r.b.Lee(), "WHERE equipo = ? AND id = ?", equipo, id)
	if err != nil {
		return Respaldo{}, err
	}
	if len(l) == 0 {
		return Respaldo{}, fallo.NoExiste("Ese respaldo no existe").T("error.respaldo.no_existe")
	}
	return l[0], nil
}

func (r *Respaldos) leer(x Respaldo) ([]byte, error) {
	d, err := os.ReadFile(filepath.Join(r.carpeta, x.Equipo, x.archivo))
	if err != nil {
		return nil, err
	}
	if s := sha256.Sum256(d); hex.EncodeToString(s[:]) != x.suma {
		return nil, fallo.Conflicto("danado", "El archivo del respaldo cambió o está dañado").T("error.respaldo.danado")
	}
	return d, nil
}

// guardar y avisar.
func (r *Respaldos) guardar(ctx context.Context, equipo, tipo, origen string, d []byte, t time.Time, a bitacora.Asiento, junto func(base.Consultor) error) (Respaldo, error) {
	x, err := r.guardarArchivo(ctx, equipo, tipo, origen, d, t, a, junto)
	if err == nil && r.Guardado != nil {
		r.Guardado(equipo)
	}
	return x, err
}

// guardarArchivo (con lo que deba quedar junto) el archivo entero y luego su renglón: lo que aparece en la lista siempre existe.
func (r *Respaldos) guardarArchivo(ctx context.Context, equipo, tipo, origen string, d []byte, t time.Time, a bitacora.Asiento, junto func(base.Consultor) error) (Respaldo, error) {
	dir := filepath.Join(r.carpeta, equipo)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Respaldo{}, err
	}
	s := sha256.Sum256(d)
	x := Respaldo{Equipo: equipo, Tipo: tipo, Origen: origen, Bytes: len(d), suma: hex.EncodeToString(s[:])}
	t = t.UTC().Truncate(time.Second)
	for {
		x.ID, x.Tomado = t.Format("20060102-150405"), t
		x.archivo = x.ID + extension[tipo]
		l, err := leerFilas(ctx, r.b.Lee(), "WHERE equipo = ? AND id = ?", equipo, x.ID)
		if err != nil {
			return Respaldo{}, err
		}
		if _, err := os.Lstat(filepath.Join(dir, x.archivo)); len(l) == 0 && errors.Is(err, os.ErrNotExist) {
			break // nunca encima de otro
		}
		t = t.Add(time.Second)
	}
	if err := escribir(filepath.Join(dir, x.archivo), d); err != nil {
		return Respaldo{}, err
	}
	err := r.b.Tx(ctx, func(tx base.Consultor) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO respaldos ("+columnas+") VALUES (?,?,?,?,?,?,?,?)", x.Equipo, x.ID, x.archivo, x.Tipo, x.Bytes, x.Tomado.Unix(), x.Origen, x.suma); err != nil {
			return err
		}
		if junto != nil {
			if err := junto(tx); err != nil {
				return err
			}
		}
		a.Despues, a.OK = &x.ID, true
		return r.bit.Anotar(ctx, tx, a)
	})
	return x, err
}

func escribir(ruta string, d []byte) error {
	f, err := os.CreateTemp(filepath.Dir(ruta), ".parcial-") // 600
	if err != nil {
		return err
	}
	_, err = f.Write(d)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	return os.Rename(f.Name(), ruta)
}

func (r *Respaldos) asiento(quien, desde, que, equipo string) bitacora.Asiento {
	return bitacora.Asiento{Quien: quien, Desde: desde, Que: "respaldo: " + que, Objeto: bitacora.Texto(equipo)}
}

func (r *Respaldos) fallar(ctx context.Context, a bitacora.Asiento, err error) error {
	a.Detalle = "no se pudo"
	if f := fallo.De(err); f != nil {
		a.Detalle = f.Mensaje
	} else {
		r.log.Error("respaldo", "que", a.Que, "error", err)
	}
	return errors.Join(err, r.bit.Asentar(context.WithoutCancel(ctx), a))
}

// Tomar lee el equipo y guarda si algo cambió. origen: boton | semanal. Uno que sale bien cuenta como el de la semana, lo pida quien lo pida.
func (r *Respaldos) Tomar(ctx context.Context, equipo, origen, quien, desde string) (x Respaldo, nuevo bool, err error) {
	if err := r.conocido(equipo); err != nil {
		return x, false, err
	}
	f := r.fuente(equipo)
	if f == nil {
		return x, false, fallo.Conflicto("a_mano", "Ese equipo no se deja respaldar solo: expórtalo de su página y súbelo").T("error.respaldo.a_mano")
	}
	if !r.mu.TryLock() {
		return x, false, fallo.Conflicto("ocupado", "Hay otro respaldo en curso").T("error.respaldo.ocupado")
	}
	defer r.mu.Unlock()
	defer func() {
		if err == nil {
			err = r.anotarIntento(context.WithoutCancel(ctx), equipo, 0)
		}
	}()
	a := r.asiento(quien, desde, "tomar", equipo)
	t := r.tarea(tareas.Respaldo, equipo, quien)
	defer t.Seguro()
	x, nuevo, err = r.tomar(ctx, equipo, origen, f, a, t)
	if nuevo {
		t.Terminar(err, "guardado "+x.ID, textos.T("tarea.respaldo.guardado", "respaldo", x.ID))
	} else {
		t.Terminar(err, "sin cambios desde "+x.ID, textos.T("tarea.respaldo.sin_cambios", "respaldo", x.ID))
	}
	return x, nuevo, err
}

func (r *Respaldos) tomar(ctx context.Context, equipo, origen string, f Fuente, a bitacora.Asiento, t *tareas.Viva) (x Respaldo, nuevo bool, err error) {
	r.muVuelo.Lock()
	vez := r.olvidos
	r.muVuelo.Unlock()
	d, err := r.pedir(ctx, equipo, f)
	if err == nil && !r.completa(equipo, d) {
		err = fallo.Equipo("La configuración llegó incompleta; no se guardó").T("error.respaldo.incompleta_sin_guardar")
	}
	if err != nil {
		return x, false, r.fallar(ctx, a, err)
	}
	t.Paso("guardando")
	r.muVuelo.Lock()
	if vez == r.olvidos {
		r.leidos[equipo+"/ahora"] = guardado{d, r.ahora()}
	}
	r.muVuelo.Unlock()
	l, err := leerFilas(ctx, r.b.Lee(), "WHERE equipo = ? AND tipo <> 'binario' ORDER BY id DESC LIMIT 1", equipo)
	if err != nil {
		return x, false, err
	}
	if len(l) > 0 {
		if antes, e := r.leer(l[0]); e == nil && bytes.Equal(ruido.ReplaceAll(antes, nil), ruido.ReplaceAll(d, nil)) {
			a.OK, a.Detalle = true, "sin cambios desde "+l[0].ID
			return l[0], false, r.bit.Asentar(ctx, a)
		}
	}
	x, err = r.guardar(ctx, equipo, r.tipo(equipo), origen, d, r.ahora(), a, nil)
	return x, err == nil, err
}

// tarea a la vista de todos mientras se le pide a un equipo. Si ni se le va a pedir (sin TFTP propio), no hay tarea.
func (r *Respaldos) tarea(clase, equipo, quien string) *tareas.Viva {
	if r.noSePuede(equipo) {
		return nil
	}
	nombre := ""
	for _, e := range r.equipos() {
		if e.ID == equipo {
			nombre = e.Nombre
		}
	}
	t := r.Tareas.Empezar(tareas.Tarea{Clase: clase, Equipo: equipo, Nombre: nombre, Quien: quien, Textos: textos.Textos{"nombre": r.nombreT(equipo)}})
	t.Paso("leyendo")
	return t
}

// Subir un archivo exportado a mano.
func (r *Respaldos) Subir(ctx context.Context, equipo string, d []byte, quien, desde string) (Respaldo, error) {
	if err := r.conocido(equipo); err != nil {
		return Respaldo{}, err
	}
	if r.fuente(equipo) != nil {
		return Respaldo{}, fallo.Conflicto("automatico", "Ese equipo se respalda con su botón").T("error.respaldo.automatico")
	}
	if len(d) == 0 || len(d) > maximo {
		return Respaldo{}, fallo.Invalido("archivo", "El archivo está vacío o pasa de 1 MB").T("error.respaldo.tamano")
	}
	r.mu.Lock() // elegir nombre y guardar van juntos
	defer r.mu.Unlock()
	return r.guardar(ctx, equipo, "binario", "subido", d, r.ahora(), r.asiento(quien, desde, "subir", equipo), nil)
}

// Ver un respaldo con sus secretos tapados.
func (r *Respaldos) Ver(ctx context.Context, equipo, id string) (string, error) {
	x, err := r.uno(ctx, equipo, id)
	if err != nil {
		return "", err
	}
	if x.Tipo == "binario" {
		return "", fallo.Conflicto("binario", "Es un archivo binario: solo se puede descargar").T("error.respaldo.binario")
	}
	d, err := r.leer(x)
	if err != nil {
		return "", err
	}
	return r.tapa.tapar(d, x.Tipo)
}

// Descargar entero, con todo. El PIN se verifica antes de llamar.
func (r *Respaldos) Descargar(ctx context.Context, equipo, id, quien, desde string) ([]byte, string, error) {
	x, err := r.uno(ctx, equipo, id)
	if err != nil {
		return nil, "", err
	}
	d, err := r.leer(x)
	if err != nil {
		return nil, "", err
	}
	a := r.asiento(quien, desde, "descargar", equipo)
	a.OK, a.Detalle = true, id
	return d, equipo + "-" + x.archivo, r.bit.Asentar(ctx, a) // sin rastro no se entrega
}

// Borrar uno. El PIN se verifica antes de llamar.
func (r *Respaldos) Borrar(ctx context.Context, equipo, id, quien, desde string) error {
	x, err := r.uno(ctx, equipo, id)
	if err != nil {
		return err
	}
	a := r.asiento(quien, desde, "borrar", equipo)
	a.OK, a.Antes = true, &id
	return r.quitar(ctx, x, a)
}

func (r *Respaldos) quitar(ctx context.Context, x Respaldo, a bitacora.Asiento) error {
	if err := r.b.Tx(ctx, func(tx base.Consultor) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM respaldos WHERE equipo = ? AND id = ?", x.Equipo, x.ID); err != nil {
			return err
		}
		return r.bit.Anotar(ctx, tx, a)
	}); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(r.carpeta, x.Equipo, x.archivo)); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Cruda es una configuración sin tapar: para leerla aquí, nunca para mandarla.
type Cruda struct {
	Renglones []string
	Tapados   []string // los mismos, uno a uno: estos sí se enseñan
	ID        string   // del respaldo; vacío si es la de ahora
	Tomado    time.Time
}

// Config de un equipo: el último respaldo, o la de «ahora» (se le pide).
func (r *Respaldos) Config(ctx context.Context, equipo string, ahora bool, quien string) (c Cruda, err error) {
	var d []byte
	if ahora {
		if r.fuente(equipo) == nil {
			return c, fallo.NoExiste("Ese equipo no se deja leer así").T("error.respaldo.no_se_lee")
		}
		d, err = r.enVivo(ctx, equipo, "ahora", quien, r.fuente(equipo))
		r.muVuelo.Lock()
		c.Tomado = r.leidos[equipo+"/ahora"].t.UTC() // pudo leerse hace un momento para otro
		r.muVuelo.Unlock()
	} else {
		var l []Respaldo
		if l, err = leerFilas(ctx, r.b.Lee(), "WHERE equipo = ? AND tipo <> 'binario' ORDER BY id DESC LIMIT 1", equipo); err != nil || len(l) == 0 {
			return c, err
		}
		c.ID, c.Tomado = l[0].ID, l[0].Tomado
		d, err = r.leer(l[0])
	}
	if err != nil {
		return c, err
	}
	c.Renglones = renglones(strings.ToValidUTF8(string(d), "�"))
	if r.tipo(equipo) != "texto" {
		return c, nil
	}
	t, err := r.tapa.tapar(d, "texto")
	if c.Tapados = renglones(t); err == nil && len(c.Tapados) != len(c.Renglones) { // sin parejas no se sabría cuál enseñar
		err = errors.New("tapar cambió cuántos renglones hay")
	}
	return c, err
}

// Cambio entre un respaldo y el anterior del mismo equipo, ya partido. Antes vacío: es el primero.
type Cambio struct {
	Respaldo
	Antes       string
	AntesTomado time.Time
	Bloques     []linea.Bloque
}

const maxRecordados = 64

// Cambios de los respaldos tomados en ese lapso, del más viejo al más nuevo, y cuándo se tomó el primero de todos.
func (r *Respaldos) Cambios(ctx context.Context, equipo string, desde, hasta time.Time) (l []Cambio, primero time.Time, err error) {
	todos, err := leerFilas(ctx, r.b.Lee(), "WHERE equipo = ? AND tipo <> 'binario' ORDER BY id", equipo)
	if err != nil {
		return nil, primero, err
	}
	for i, x := range todos {
		if i == 0 {
			primero = x.Tomado
		}
		if x.Tomado.Before(desde) || x.Tomado.After(hasta) {
			continue
		}
		c := Cambio{Respaldo: x}
		if i > 0 {
			c.Antes, c.AntesTomado = todos[i-1].ID, todos[i-1].Tomado
			if c.Bloques, err = r.bloques(ctx, todos[i-1], x); err != nil {
				return nil, primero, err
			}
		}
		l = append(l, c)
	}
	return l, primero, nil
}

// bloques que cambian entre dos. Un respaldo guardado no cambia: se recuerda.
func (r *Respaldos) bloques(ctx context.Context, a, b Respaldo) ([]linea.Bloque, error) {
	k := a.Equipo + " " + a.suma + " " + b.suma
	r.muVuelo.Lock()
	l, hay := r.partidos[k]
	r.muVuelo.Unlock()
	if hay {
		return l, nil
	}
	c, err := r.Comparar(ctx, a.Equipo, a.ID, b.ID, "")
	if f := fallo.De(err); f != nil && f.Codigo == "danado" || errors.Is(err, os.ErrNotExist) { // dañado o sin archivo no tira la línea: de ese lapso no se sabe qué cambió
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	filas := make([]linea.Fila, 0, len(c.Filas))
	for _, f := range c.Filas {
		filas = append(filas, linea.Fila(f))
	}
	l = linea.Partir(filas, b.Tipo == "json")
	for i := range l { // son pedazos de las dos configuraciones enteras: se guarda solo lo que cambió
		l[i].Nombre = strings.Clone(l[i].Nombre)
		for j := range l[i].Filas {
			f := &l[i].Filas[j]
			f.A, f.B = copiado(f.A), copiado(f.B)
		}
	}
	r.muVuelo.Lock()
	defer r.muVuelo.Unlock()
	if len(r.partidos) >= maxRecordados {
		clear(r.partidos)
	}
	r.partidos[k] = l
	return l, nil
}

func copiado(s *string) *string {
	if s == nil {
		return nil
	}
	c := strings.Clone(*s)
	return &c
}

// Olvidar lo leído en vivo: quien sigue lo vuelve a pedir.
func (r *Respaldos) Olvidar(equipo string) {
	r.muVuelo.Lock()
	defer r.muVuelo.Unlock()
	r.olvidos++
	delete(r.leidos, equipo+"/ahora")
	delete(r.vuelos, equipo+"/ahora") // la que va en camino empezó antes
}

// TapadosDePuerto: los mismos renglones que DePuerto, uno a uno, tapados.
func (c Cruda) TapadosDePuerto(puerto string) []string {
	r, _ := lineasDePuerto(strings.Join(c.Tapados, "\n"), puerto)
	return r
}

// DePuerto: sus renglones y los generales. Falso si no está.
func (c Cruda) DePuerto(puerto string) (bloque, generales []string, hay bool) {
	bloque, hay = lineasDePuerto(strings.Join(c.Renglones, "\n"), puerto)
	for _, l := range c.Renglones {
		if !strings.HasPrefix(l, " ") {
			generales = append(generales, l)
		}
	}
	return bloque, generales, hay
}

// lado de una comparación: un respaldo, lo que corre «ahora» o lo que hay en el «arranque».
func (r *Respaldos) lado(ctx context.Context, equipo, valor, quien string) (string, error) {
	var d []byte
	tipo := r.tipo(equipo)
	switch valor {
	case "ahora", "arranque":
		f := r.fuente(equipo)
		if valor == "arranque" {
			f = r.deArranque(equipo)
		}
		if f == nil {
			return "", fallo.NoExiste("Ese equipo no se deja leer así").T("error.respaldo.no_se_lee")
		}
		var err error
		if d, err = r.enVivo(ctx, equipo, valor, quien, f); err != nil {
			return "", err
		}
	default:
		x, err := r.uno(ctx, equipo, valor)
		if err != nil {
			return "", err
		}
		if x.Tipo == "binario" {
			return "", fallo.NoExiste("Es un archivo binario: solo se puede descargar").T("error.respaldo.binario")
		}
		if d, err = r.leer(x); err != nil {
			return "", err
		}
		tipo = x.Tipo
	}
	if tipo == "texto" {
		d = certificado.ReplaceAll(d, []byte("$1\n"))
	}
	return r.tapa.tapar(d, tipo)
}

// vuelo es una lectura en vivo que otros pueden estar esperando también.
type vuelo struct {
	esperan int
	listo   chan struct{}
	d       []byte
	err     error
}

func (r *Respaldos) ocupado(equipo string) bool {
	if r.Ocupado == nil {
		return false
	}
	si, _ := r.Ocupado(equipo)
	return si
}

// pedir la configuración, si nada la está cambiando; si empezó a cambiar mientras se leía, no vale.
func (r *Respaldos) pedir(ctx context.Context, equipo string, f Fuente) ([]byte, error) {
	var si bool
	var vez int64
	if r.Ocupado != nil {
		si, vez = r.Ocupado(equipo)
	}
	var d []byte
	var err error
	if !si {
		if d, err = f(ctx); err != nil || r.Ocupado == nil {
			return d, err
		}
		x, otra := r.Ocupado(equipo)
		si = x || otra != vez
	}
	if si {
		return nil, fallo.Conflicto("ocupado", "Hay otra acción en curso: vuelve a intentarlo").T("error.accion.ocupado")
	}
	return d, nil
}

// enVivo da lo recién leído o lo lee. Los que esperan lo mismo comparten una sola lectura, salga como salga; una empezada termina aunque todos se vayan,
// y una que aún espera su turno no se hace si ya no la espera nadie.
func (r *Respaldos) enVivo(ctx context.Context, equipo, valor, quien string, f Fuente) ([]byte, error) {
	k := equipo + "/" + valor
	r.muVuelo.Lock()
	if g := r.leidos[k]; r.ahora().Sub(g.t) <= fresco {
		r.muVuelo.Unlock()
		return g.d, nil
	}
	v := r.vuelos[k]
	if v == nil {
		v = &vuelo{listo: make(chan struct{})}
		r.vuelos[k] = v
		go r.volar(context.WithoutCancel(ctx), v, equipo, valor, quien, f)
	}
	v.esperan++
	r.muVuelo.Unlock()
	select {
	case <-v.listo:
		return v.d, v.err
	case <-ctx.Done():
		r.muVuelo.Lock()
		v.esperan--
		r.muVuelo.Unlock()
		return nil, ctx.Err()
	}
}

func (r *Respaldos) volar(ctx context.Context, v *vuelo, equipo, valor, quien string, f Fuente) {
	k := equipo + "/" + valor
	v.err = errInterrumpida
	defer func() {
		if x := recover(); x != nil { // fuera de la petición: un pánico aquí tiraría el núcleo
			r.log.Error("lectura en vivo", "equipo", equipo, "error", fmt.Sprint(x))
		}
		r.muVuelo.Lock()
		if r.vuelos[k] == v { // si se olvidó mientras iba, lo suyo ya no vale para los demás
			if v.err == nil {
				r.leidos[k] = guardado{v.d, r.ahora()}
			}
			delete(r.vuelos, k)
		}
		r.muVuelo.Unlock()
		close(v.listo)
	}()
	r.mu.Lock() // uno a la vez
	defer r.mu.Unlock()
	r.muVuelo.Lock()
	if v.esperan == 0 { // se fueron todos antes de pedirla; quien llegue después empieza otra
		delete(r.vuelos, k)
		r.muVuelo.Unlock()
		return
	}
	r.muVuelo.Unlock()
	ctx, fin := context.WithTimeout(ctx, topeLeer)
	defer fin()
	t := r.tarea(tareas.LeerConfig, equipo, quien)
	defer t.Seguro()
	d, err := r.pedir(ctx, equipo, f)
	if err == nil && !r.completa(equipo, d) {
		err = fallo.Equipo("La configuración llegó incompleta").T("error.respaldo.incompleta")
	}
	if err != nil {
		r.log.Warn("lectura en vivo", "equipo", equipo, "error", err)
	}
	v.d, v.err = d, err
	t.Terminar(err, "configuración leída", textos.T("tarea.leida"))
}

var errInterrumpida = errors.New("la lectura se interrumpió")

// Comparar dos lados enteros.
func (r *Respaldos) Comparar(ctx context.Context, equipo, a, b, quien string) (Comparacion, error) {
	if err := r.conocido(equipo); err != nil {
		return Comparacion{}, err
	}
	x, err := r.lado(ctx, equipo, a, quien)
	if err != nil {
		return Comparacion{}, err
	}
	y, err := r.lado(ctx, equipo, b, quien)
	if err != nil {
		return Comparacion{}, err
	}
	return r.unaComparacion(ctx, renglones(x), renglones(y), a, b)
}

// unaComparacion a la vez: las demás esperan su turno mientras su petición siga viva.
func (r *Respaldos) unaComparacion(ctx context.Context, x, y []string, a, b string) (Comparacion, error) {
	select {
	case r.turno <- struct{}{}:
	case <-ctx.Done():
		return Comparacion{}, ctx.Err()
	}
	defer func() { <-r.turno }()
	return comparar(ctx, x, y, a, b)
}

// CompararPuertos de un mismo respaldo del switch.
func (r *Respaldos) CompararPuertos(ctx context.Context, equipo, respaldo, a, b, quien string) (Comparacion, error) {
	if equipo != "switch" && !r.esOtro(equipo) {
		return Comparacion{}, fallo.NoExiste("Solo el switch tiene puertos que comparar").T("error.respaldo.solo_switch")
	}
	t, err := r.lado(ctx, equipo, respaldo, quien)
	if err != nil {
		return Comparacion{}, err
	}
	x, hayA := lineasDePuerto(t, a)
	y, hayB := lineasDePuerto(t, b)
	if !hayA || !hayB {
		return Comparacion{}, fallo.NoExiste("Ese puerto no está en el respaldo").T("error.respaldo.puerto")
	}
	return r.unaComparacion(ctx, x, y, a, b)
}

// Automatico: uno por semana; si falla, espera cada vez más, y sin TFTP propio ni lo intenta. Un equipo que falla no detiene al otro. Y poda.
func (r *Respaldos) Automatico(ctx context.Context, horaBuena bool) error {
	var mal error
	for _, e := range r.equipos() {
		if r.fuente(e.ID) == nil {
			continue
		}
		if r.revisar(ctx, e.ID); r.noSePuede(e.ID) || r.ocupado(e.ID) { // se toma en la vuelta siguiente
			continue
		}
		cuando, fallas, err := r.intento(ctx, e.ID)
		if err != nil {
			return err
		}
		espera := cadaSemana
		if fallas > 0 {
			espera = esperaTras(fallas)
		}
		if r.ahora().Sub(cuando) < espera {
			continue
		}
		_, _, err = r.Tomar(ctx, e.ID, "semanal", "automático", "127.0.0.1")
		if f := fallo.De(err); f != nil && f.Codigo == "ocupado" { // chocó con otro: en la vuelta siguiente, sin contarlo como falla
			continue
		}
		if err != nil {
			mal = errors.Join(mal, fmt.Errorf("%s: %w", e.ID, err))
			if err := r.anotarIntento(ctx, e.ID, fallas+1); err != nil {
				return err
			}
		}
	}
	if !horaBuena { // con la hora mal puesta no se borra nada
		return mal
	}
	return errors.Join(mal, r.podar(ctx))
}

// podar: seis meses. El más nuevo de cada equipo nunca se borra, ni lo que se subió a mano.
func (r *Respaldos) podar(ctx context.Context) error {
	corte := r.ahora().AddDate(0, -Meses, 0).Unix()
	ids := []string{} // los configurados y los que solo quedan en la tabla: un switch quitado también se poda (1.16)
	for _, e := range r.equipos() {
		ids = append(ids, e.ID)
	}
	f, err := r.b.Lee().QueryContext(ctx, "SELECT DISTINCT equipo FROM respaldos")
	if err != nil {
		return err
	}
	for f.Next() {
		var e string
		if err := f.Scan(&e); err != nil {
			f.Close()
			return err
		}
		if !slices.Contains(ids, e) {
			ids = append(ids, e)
		}
	}
	if err := errors.Join(f.Err(), f.Close()); err != nil {
		return err
	}
	for _, e := range ids {
		l, err := leerFilas(ctx, r.b.Lee(), "WHERE equipo = ? AND origen <> 'subido' ORDER BY id DESC", e)
		if err != nil {
			return err
		}
		for i, x := range l {
			if i > 0 && x.Tomado.Unix() < corte {
				a := r.asiento("automático", "127.0.0.1", "podar", e)
				a.OK, a.Antes, a.Detalle = true, &x.ID, "más de 6 meses"
				if err := r.quitar(ctx, x, a); err != nil {
					return err
				}
			}
		}
		if err := r.huerfanos(ctx, e); err != nil {
			return err
		}
	}
	return nil
}

// huerfanos: archivos de la carpeta de un equipo sin fila (o un .parcial de una escritura cortada), de hace más de una hora (1.16).
func (r *Respaldos) huerfanos(ctx context.Context, equipo string) error {
	d := filepath.Join(r.carpeta, equipo)
	es, err := os.ReadDir(d)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	l, err := leerFilas(ctx, r.b.Lee(), "WHERE equipo = ?", equipo)
	if err != nil {
		return err
	}
	conFila := map[string]bool{}
	for _, x := range l {
		conFila[x.archivo] = true
	}
	for _, x := range es {
		i, err := x.Info()
		if err != nil || x.IsDir() || conFila[x.Name()] || r.ahora().Sub(i.ModTime()) < time.Hour {
			continue
		}
		if err := os.Remove(filepath.Join(d, x.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// esperaTras cuántas fallas seguidas.
func esperaTras(fallas int) time.Duration {
	return min(reintento<<min(max(fallas, 1)-1, 3), cadaSemana)
}

// claveFallas en ajustes: sin columna nueva, volver a la versión anterior no exige reponer los datos.
func claveFallas(equipo string) string { return "respaldo_fallas " + equipo }

func (r *Respaldos) intento(ctx context.Context, equipo string) (cuando time.Time, fallas int, err error) {
	var t int64
	var ok bool
	err = r.b.Lee().QueryRowContext(ctx, "SELECT cuando, ok, COALESCE((SELECT CAST(valor AS INTEGER) FROM ajustes WHERE clave = ?), 1) FROM respaldo_intentos WHERE equipo = ?", claveFallas(equipo), equipo).Scan(&t, &ok, &fallas)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, 0, nil
	}
	if fallas = max(fallas, 1); ok {
		fallas = 0
	}
	return time.Unix(t, 0), fallas, err
}

func (r *Respaldos) anotarIntento(ctx context.Context, equipo string, fallas int) error {
	return r.b.Tx(ctx, func(tx base.Consultor) error {
		if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO respaldo_intentos VALUES (?,?,?)", equipo, r.ahora().Unix(), fallas == 0); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO ajustes VALUES (?,?)", claveFallas(equipo), strconv.Itoa(fallas))
		return err
	})
}

// sinTFTP es el detalle técnico, para Salud y el log; a quien lo pide se le dice en llano.
const sinTFTP = "el puerto 69 de la Pi no es de Tonatiuh (falta la capa tftp)"

// Revisar si a cada equipo se le puede leer ahora, sin pedirle nada: se sabe antes de intentarlo.
func (r *Respaldos) Revisar(ctx context.Context) {
	for _, e := range r.equipos() {
		if r.fuente(e.ID) != nil {
			r.revisar(ctx, e.ID)
		}
	}
}

func (r *Respaldos) revisar(ctx context.Context, equipo string) {
	listo := r.listo(equipo)
	if listo == nil {
		return
	}
	err := listo(ctx)
	switch f := fallo.De(err); {
	case err == nil:
		r.sinIntentar.Store(equipo, "")
	case f != nil && f.Codigo == "sin_tftp":
		if antes, _ := r.sinIntentar.Swap(equipo, f.Mensaje); antes != f.Mensaje {
			r.log.Warn("no se le puede pedir la configuración", "equipo", equipo, "motivo", sinTFTP)
		}
	default:
		r.sinIntentar.Delete(equipo)
	}
}

func (r *Respaldos) noSePuede(equipo string) bool {
	m, hay := r.sinIntentar.Load(equipo)
	return hay && m != ""
}

// Hallazgos para Salud: lo que no se está respaldando solo.
func (r *Respaldos) Hallazgos(ctx context.Context) (l []informes.Hallazgo) {
	for _, e := range r.equipos() {
		if r.fuente(e.ID) == nil {
			continue
		}
		h := informes.Hallazgo{Nivel: "revisar", Regla: "respaldo", Objeto: e.Nombre, Textos: textos.Textos{"objeto": r.nombreT(e.ID)}}
		if r.noSePuede(e.ID) {
			h.Que = "No se respalda solo: " + sinTFTP
			h.Textos = h.Textos.Con("que", textos.T("hallazgo.respaldo.sin_tftp_que")).Con("revisar", textos.T("hallazgo.respaldo.sin_tftp_revisar"))
			h.Revisar = "Cuando la app anterior ya no use el puerto 69, poner la capa tftp; el respaldo se toma solo en la hora siguiente"
			l = append(l, h)
			continue
		}
		_, n, err := r.intento(ctx, e.ID)
		if err != nil {
			r.log.Error("respaldos: leer intentos", "error", err)
		}
		if n == 0 {
			continue
		}
		h.Que = fmt.Sprintf("El respaldo automático falló %d veces seguidas", n)
		if n == 1 {
			h.Que = "El último respaldo automático falló"
		}
		h.Revisar = fmt.Sprintf("El motivo está en la bitácora. Espera %d h entre intento e intento; «Tomar respaldo» lo intenta ya", int(esperaTras(n).Hours()))
		h.Textos = h.Textos.Con("que", textos.T("hallazgo.respaldo.fallo_que", "n", n)).Con("revisar", textos.T("hallazgo.respaldo.fallo_revisar", "espera", int(esperaTras(n).Seconds())))
		l = append(l, h)
	}
	return l
}
