package ejecutor

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"tonatiuh/backend/internal/controlador"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/textos"
)

const (
	porHora      = 5 // bloqueos; desbloquear no cuenta
	topeBloqueo  = 2 * time.Minute
	duraBloqueo  = 30
	vigenteLista = time.Minute
	maxIntocable = 200
	maxCrudo     = 4 << 10
)

// ConfigWifi del controlador. Vacía = apagado.
type ConfigWifi struct {
	controlador.Config
	Diario string // JSONL; vacío, solo en memoria
}

// Bloqueos en el Wi-Fi: lo único que se le escribe al controlador. Sin configurar no abre ninguna conexión.
type Bloqueos struct {
	c       ConfigWifi
	guardia *Guardia
	red     func(origen string) string
	log     *slog.Logger
	ahora   func() time.Time
	abrir   func(context.Context, controlador.Config) (*controlador.Sesion, error)

	turno  sync.Mutex // un cambio a la vez
	lee    sync.Mutex // una lectura a la vez
	mu     sync.Mutex
	lista  []ordenes.Excluido
	leida  time.Time // de `lista`; cero = nunca
	mirada time.Time // la última vez que se intentó
	malo   error     // cómo salió
	hechos map[string]*ordenes.CambioWifi
	orden  []string
	curso  *ordenes.CambioWifi
	vivas  sync.WaitGroup
}

// NuevosBloqueos. Los que se cortaron a la mitad quedan por revisar: al arrancar no se escribe ni se lee nada del controlador.
func NuevosBloqueos(c ConfigWifi, g *Guardia, red func(string) string, log *slog.Logger, ahora func() time.Time) (*Bloqueos, error) {
	b := &Bloqueos{c: c, guardia: g, red: red, log: log, ahora: ahora, abrir: controlador.Abrir, hechos: map[string]*ordenes.CambioWifi{}}
	return b, b.leerDiario()
}

// Esperar a que termine lo que esté en curso.
func (b *Bloqueos) Esperar() { b.vivas.Wait() }

func (b *Bloqueos) faltan() []string {
	l := b.c.Faltan()
	if _, err := os.Stat(b.c.Intocables()); err != nil { // que exista y no sirva es otra cosa: se dice
		l = append(l, "intocables")
	}
	return l
}

func noConfigurado() error {
	return fallo.NoDisponible("ejecutor", "Bloquear en el Wi-Fi no está configurado en el ejecutor").T("error.bloqueo.no_configurado").Con(map[string]any{"motivo": "no_configurado"})
}

// intocables se relee cada vez: editarla no pide reiniciar. Vacía o con algo raro, no vale ninguna.
func (b *Bloqueos) intocables() ([]ordenes.Intocable, error) {
	f, err := os.Open(b.c.Intocables())
	if err != nil {
		return nil, errors.New("no se puede leer")
	}
	defer f.Close()
	x := json.NewDecoder(io.LimitReader(f, 64<<10))
	x.DisallowUnknownFields()
	var l []ordenes.Intocable
	if err := x.Decode(&l); err != nil {
		return nil, errors.New("no se entiende")
	}
	if _, err := x.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("no se entiende")
	}
	switch {
	case len(l) == 0:
		return nil, errors.New("está vacía")
	case len(l) > maxIntocable:
		return nil, fmt.Errorf("pasa de %d", maxIntocable)
	}
	for i := range l {
		l[i].Nombre, l[i].Porque = strings.TrimSpace(l[i].Nombre), strings.TrimSpace(l[i].Porque)
		l[i].MAC = lectura.MAC(l[i].MAC)
		if l[i].MAC == "" || l[i].Porque == "" || utf8.RuneCountInString(l[i].Porque) > 100 || utf8.RuneCountInString(l[i].Nombre) > 60 || strings.IndexFunc(l[i].Nombre+l[i].Porque, unicode.IsControl) >= 0 || slices.ContainsFunc(l[:i], func(x ordenes.Intocable) bool { return x.MAC == l[i].MAC }) {
			return nil, fmt.Errorf("renglón %d inválido", i+1)
		}
	}
	return l, nil
}

func sinIntocables(err error) error {
	return fallo.NoDisponible("ejecutor", "La lista de intocables no sirve (%v): no se toca nada", err).T("error.bloqueo.intocables", "motivo", err.Error()).Con(map[string]any{"motivo": "intocables"})
}

// estadoDe un error del controlador.
func estadoDe(err error) string {
	switch {
	case err == nil:
		return ordenes.WifiListo
	case errors.Is(err, controlador.ErrHuella):
		return ordenes.WifiHuella
	case errors.Is(err, controlador.ErrLlave):
		return ordenes.WifiLlave
	case errors.Is(err, controlador.ErrRechaza):
		return ordenes.WifiRechaza
	case errors.Is(err, controlador.ErrIlegible):
		return ordenes.WifiIlegible
	}
	return ordenes.WifiNoContesta
}

// delControlador lo dice para una persona, sin lo crudo.
func delControlador(err error) *fallo.Fallo {
	switch estadoDe(err) {
	case ordenes.WifiHuella:
		return fallo.Equipo("La huella SSH del controlador no es la guardada: no se le manda nada").T("error.controlador.huella").Con(map[string]any{"motivo": "huella"})
	case ordenes.WifiLlave:
		return fallo.Equipo("El controlador no aceptó la llave de Tonatiuh").T("error.controlador.llave")
	case ordenes.WifiRechaza:
		return fallo.Equipo("El controlador rechazó la orden").T("error.controlador.rechaza")
	case ordenes.WifiIlegible:
		return fallo.Equipo("El controlador contestó algo que Tonatiuh no reconoce").T("error.controlador.ilegible")
	}
	return fallo.Equipo("El controlador Wi-Fi no contesta").T("error.controlador.no_contesta")
}

func (b *Bloqueos) poner(l []ordenes.Excluido, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := b.ahora()
	b.mirada, b.malo = t, err
	if err == nil {
		b.lista, b.leida = l, t
	}
}

// mirar la lista: a lo más una sesión por minuto (también si la última salió mal o si el PIN es malo), y nunca mientras corre un cambio.
func (b *Bloqueos) mirar(ctx context.Context) ([]ordenes.Excluido, error) {
	b.lee.Lock()
	defer b.lee.Unlock()
	b.mu.Lock()
	hace := b.ahora().Sub(b.mirada)
	l, malo, vale := b.lista, b.malo, !b.mirada.IsZero() && hace >= 0 && hace < vigenteLista
	curso, nunca := b.curso != nil, b.leida.IsZero() && b.malo == nil
	b.mu.Unlock()
	if vale || curso && !nunca {
		return l, malo
	}
	if curso {
		return nil, controlador.ErrNoContesta
	}
	ctx, fin := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer fin()
	s, err := b.abrir(ctx, b.c.Config)
	if err == nil {
		l, err = s.Leer(ctx)
		s.Cerrar()
	}
	if err != nil {
		b.log.Warn("lista del controlador Wi-Fi", "error", err)
	}
	b.poner(l, err)
	return l, err
}

// Ver lo que hay, sin cambiar nada. Sin leer, nada más si está puesto.
func (b *Bloqueos) Ver(ctx context.Context, leer bool) ordenes.Wifi {
	r := ordenes.Wifi{Estado: ordenes.WifiNoConfigurado, Faltan: b.faltan(), Maximo: porHora}
	if l, err := b.intocables(); err == nil {
		r.Intocables = &l
	} else if !slices.Contains(r.Faltan, "intocables") {
		r.MotivoNo = err.Error()
	}
	if len(r.Faltan) == 0 {
		r.Estado = ordenes.WifiListo
		if leer {
			_, err := b.mirar(ctx)
			r.Estado = estadoDe(err)
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(r.Faltan) == 0 && !b.leida.IsZero() {
		t, l := b.leida.UTC(), slices.Clone(b.lista)
		r.Leido, r.Excluidos = &t, &l
	}
	n, libre := b.quedan()
	r.Quedan, r.Libre = &n, libre
	if b.curso != nil {
		c := *b.curso
		r.EnCurso = &c
	}
	return r
}

// quedan bloqueos en esta hora, y si ninguno, cuándo. Con el candado.
func (b *Bloqueos) quedan() (int, *time.Time) {
	var l []time.Time
	for _, c := range b.hechos {
		if c.Accion == ordenes.Bloquear && b.ahora().Sub(c.Inicio) < time.Hour { // uno «del futuro» (la hora regresó) también cuenta
			l = append(l, c.Inicio)
		}
	}
	if len(l) < porHora {
		return porHora - len(l), nil
	}
	slices.SortFunc(l, func(a, b time.Time) int { return b.Compare(a) })
	t := l[porHora-1].Add(time.Hour).UTC()
	return 0, &t
}

// validar lo que se sabe sin el PIN.
func (b *Bloqueos) validar(ctx context.Context, o ordenes.Bloqueo) error {
	if len(b.faltan()) > 0 { // sin controlador no hay nada que cuidar: se dice primero (0.1, de fábrica)
		return noConfigurado()
	}
	if b.red(o.Origen) == "" {
		return fallo.Prohibido("origen", "Solo desde la red de la casa o la VPN").T("error.accion.origen")
	}
	if o.Accion != ordenes.Bloquear && o.Accion != ordenes.Desbloquear {
		return fallo.Invalido("accion", "Acción desconocida").T("error.accion.desconocida")
	}
	if controlador.Punto(o.MAC) == "" {
		return fallo.Invalido("mac", "Esa MAC no es de un solo aparato: no se puede bloquear").T("error.bloqueo.mac")
	}
	if o.Accion == ordenes.Bloquear {
		if err := b.tocable(o.MAC); err != nil {
			return err
		}
	}
	l, err := b.mirar(ctx)
	if err != nil {
		return delControlador(err)
	}
	if err := enLista(l, o.Accion, o.MAC); err != nil {
		return err
	}
	if o.Accion == ordenes.Bloquear {
		b.mu.Lock()
		n, libre := b.quedan()
		b.mu.Unlock()
		if n == 0 {
			f := fallo.Demasiados("A lo más %d bloqueos por hora; el siguiente, desde %s", porHora, libre.Format(time.RFC3339)).T("error.bloqueo.tope", "n", porHora, "libre", *libre)
			f.Codigo = "tope"
			return f
		}
	}
	switch {
	case o.Confirmado:
		return nil
	case o.Accion == ordenes.Bloquear:
		return fallo.FaltaConfirmar("Confirma que es %s: se queda sin este Wi-Fi", o.MAC).T("error.bloqueo.confirmar", "mac", o.MAC)
	}
	return fallo.FaltaConfirmar("Confirma que es %s: podrá volver a entrar", o.MAC).T("error.bloqueo.confirmar_quitar", "mac", o.MAC)
}

func (b *Bloqueos) tocable(mac string) error {
	l, err := b.intocables()
	if err != nil {
		b.log.Error("lista de intocables", "error", err)
		return sinIntocables(err)
	}
	if i := slices.IndexFunc(l, func(x ordenes.Intocable) bool { return x.MAC == mac }); i >= 0 {
		n := cmp.Or(l[i].Nombre, l[i].Porque) // Release escribe solo el porqué; el nombre lo pone el núcleo con el inventario
		return fallo.Prohibido("intocable", "«%s» (%s) es intocable: no se bloquea", n, mac).T("error.bloqueo.intocable", "mac", mac, "nombre", n)
	}
	return nil
}

// enLista: si lo que se pide tiene sentido con lo que hay.
func enLista(l []ordenes.Excluido, accion, mac string) error {
	i := slices.IndexFunc(l, func(x ordenes.Excluido) bool { return x.MAC == mac })
	switch {
	case accion == ordenes.Bloquear && i >= 0 && l[i].Tipo != ordenes.WifiDelControlador: // a la que excluyó él por un rato sí se le pone la de a mano
		return fallo.Conflicto("ya", "%s ya está bloqueada", mac).T("error.bloqueo.ya", "mac", mac)
	case accion == ordenes.Bloquear:
		return nil
	case i < 0:
		return fallo.Conflicto("no_esta", "%s no está en la lista del controlador", mac).T("error.bloqueo.no_esta", "mac", mac)
	case l[i].Tipo == ordenes.WifiDelControlador:
		return fallo.Conflicto("del_controlador", "La excluyó el controlador por su cuenta: él la quita").T("error.bloqueo.del_controlador")
	case l[i].Tipo != ordenes.WifiAMano:
		return fallo.Conflicto("no_reconoce", "No se sabe por qué está excluida: quítala en el controlador").T("error.bloqueo.no_reconoce")
	}
	return nil
}

// Cambiar acepta uno (o dice por qué no) y lo corre aparte.
func (b *Bloqueos) Cambiar(ctx context.Context, o ordenes.Bloqueo) (ordenes.CambioWifi, error) {
	nada := ordenes.CambioWifi{}
	if !ids.Valido(o.ID) {
		return nada, fallo.Invalido("id", "Falta el identificador de la acción").T("error.accion.falta_id")
	}
	if err := b.validar(ctx, o); err != nil {
		return nada, err
	}
	if err := b.guardia.Verificar(o.PIN); err != nil {
		return nada, err
	}
	if ctx.Err() != nil { // quien pidió ya no espera
		return nada, fallo.NoDisponible("ejecutor", "El ejecutor no contesta").T("error.ejecutor.no_contesta")
	}
	if !b.turno.TryLock() {
		return nada, fallo.Conflicto("ocupado", "Hay otro bloqueo en curso: vuelve a intentarlo").T("error.bloqueo.ocupado")
	}
	b.mu.Lock()
	n, libre := b.quedan() // otra vez, ya con el turno: dos a la vez no pasan del tope
	repetido := b.hechos[o.ID] != nil
	b.mu.Unlock()
	if o.Accion == ordenes.Bloquear && n == 0 {
		b.turno.Unlock()
		f := fallo.Demasiados("A lo más %d bloqueos por hora; el siguiente, desde %s", porHora, libre.Format(time.RFC3339)).T("error.bloqueo.tope", "n", porHora, "libre", *libre)
		f.Codigo = "tope"
		return nada, f
	}
	if repetido {
		b.turno.Unlock()
		return nada, fallo.Invalido("id", "Falta el identificador de la acción").T("error.accion.falta_id")
	}
	c := ordenes.CambioWifi{ID: o.ID, Accion: o.Accion, MAC: o.MAC, Fase: ordenes.EnCurso, Inicio: b.ahora().UTC(), DuraS: duraBloqueo}
	if err := b.recordar(c, true); err != nil {
		b.turno.Unlock()
		b.log.Error("diario de bloqueos", "error", err)
		return nada, fallo.NoDisponible("ejecutor", "No se pudo anotar la acción: no se hizo nada").T("error.ejecutor.sin_anotar").Con(map[string]any{"motivo": "diario"})
	}
	b.vivas.Go(func() {
		defer b.turno.Unlock()
		x, fin := context.WithTimeout(context.WithoutCancel(ctx), topeBloqueo)
		defer fin()
		b.correr(x, c)
	})
	return c, nil
}

// Estado de un cambio.
func (b *Bloqueos) Estado(id string) (ordenes.CambioWifi, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if c := b.hechos[id]; c != nil {
		return *c, nil
	}
	return ordenes.CambioWifi{}, fallo.NoExiste("Ese cambio no existe").T("error.bloqueo.no_existe")
}

func (b *Bloqueos) paso(c *ordenes.CambioWifi, p string) {
	c.Paso = p
	_ = b.recordar(*c, false)
}

func (b *Bloqueos) correr(ctx context.Context, c ordenes.CambioWifi) {
	defer func() {
		if x := recover(); x != nil { // ningún intento se queda sin final
			b.log.Error("bloqueo interrumpido", "error", fmt.Sprint(x))
			c.Quedo = ordenes.QuedoNoSeSabe
			b.cerrar(c, ordenes.Revisar, "bloqueo.detalle.no_se_sabe", nil)
		}
	}()
	mal := func(err error) { // sin haber mandado nada que cambie algo
		f := fallo.De(err)
		if f == nil {
			f = delControlador(err)
		}
		c.Detalle, c.Textos = f.Mensaje, textos.Textos{"detalle": *f.Texto}
		b.cerrar(c, ordenes.Fallo, "", err)
	}
	b.paso(&c, "conectando")
	c.Quedo, c.Sesion = ordenes.QuedoNoSeSabe, "no_aplica"
	s, err := b.abrir(ctx, b.c.Config)
	if err != nil {
		b.poner(nil, err)
		mal(err)
		return
	}
	defer func() { s.Cerrar() }()
	l, err := s.Leer(ctx)
	b.poner(l, err)
	if err == nil {
		c.Quedo = quedo(l, c.MAC)
		err = enLista(l, c.Accion, c.MAC)
	}
	if err == nil && c.Accion == ordenes.Bloquear {
		err = b.tocable(c.MAC) // pudo agregarse mientras tanto
	}
	if err != nil {
		mal(err)
		return
	}
	b.paso(&c, "escribiendo")
	if c.Accion == ordenes.Bloquear {
		err = s.Bloquear(ctx, c.MAC, ordenes.Marca(c.ID))
	} else {
		err = s.Desbloquear(ctx, c.MAC)
	}
	if err != nil && !s.Escribi {
		mal(err)
		return
	}
	escribir := err
	if err == nil && c.Accion == ordenes.Bloquear {
		b.paso(&c, "sacando")
		c.Sesion = "se_pidio"
		if err := s.Sacar(ctx, c.MAC); err != nil {
			c.Sesion = "no_se_pudo"
			c.Crudo = recortar(err.Error())
		}
	}
	b.paso(&c, "leyendo")
	l, err = s.Leer(ctx)
	if err != nil { // se cortó: se vuelve a leer, una vez. Nunca se repite lo escrito
		s.Cerrar()
		var otra *controlador.Sesion
		if otra, err = b.abrir(ctx, b.c.Config); err == nil {
			s = otra
			l, err = s.Leer(ctx)
		}
	}
	b.poner(l, err)
	if err != nil {
		c.Quedo = ordenes.QuedoNoSeSabe
		b.cerrar(c, ordenes.Revisar, "bloqueo.detalle.no_se_sabe", errors.Join(escribir, err))
		return
	}
	c.Quedo = quedo(l, c.MAC)
	switch {
	case c.Accion == ordenes.Bloquear && c.Quedo == ordenes.QuedoBloqueado && c.Sesion != "se_pidio":
		c.Sesion = "no_se_pudo"
		b.cerrar(c, ordenes.Hecha, "bloqueo.detalle.sin_sacar", escribir)
	case c.Accion == ordenes.Bloquear && c.Quedo == ordenes.QuedoBloqueado:
		b.cerrar(c, ordenes.Hecha, "bloqueo.detalle.bloqueado", nil)
	case c.Accion == ordenes.Desbloquear && c.Quedo == ordenes.QuedoLibre:
		b.cerrar(c, ordenes.Hecha, "bloqueo.detalle.libre", escribir)
	case c.Quedo == ordenes.QuedoNoSeSabe:
		b.cerrar(c, ordenes.Revisar, "bloqueo.detalle.no_se_sabe", escribir)
	case escribir != nil:
		mal(escribir)
	case c.Accion == ordenes.Bloquear:
		b.cerrar(c, ordenes.Fallo, "bloqueo.detalle.no_quedo", nil)
	default:
		b.cerrar(c, ordenes.Fallo, "bloqueo.detalle.sigue", nil)
	}
}

// quedo según la lista. La que excluyó el controlador por un rato no cuenta como bloqueada.
func quedo(l []ordenes.Excluido, mac string) string {
	i := slices.IndexFunc(l, func(x ordenes.Excluido) bool { return x.MAC == mac })
	switch {
	case i < 0 || l[i].Tipo == ordenes.WifiDelControlador:
		return ordenes.QuedoLibre
	case l[i].Tipo == ordenes.WifiAMano:
		return ordenes.QuedoBloqueado
	}
	return ordenes.QuedoNoSeSabe
}

var detalleBloqueo = map[string]string{
	"bloqueo.detalle.bloqueado":  "Bloqueado: está en la lista del controlador",
	"bloqueo.detalle.sin_sacar":  "Bloqueado, pero no se le pudo pedir que lo sacara: puede seguir conectado",
	"bloqueo.detalle.libre":      "Desbloqueado: ya no está en la lista del controlador",
	"bloqueo.detalle.no_quedo":   "El controlador aceptó la orden, pero no quedó en su lista",
	"bloqueo.detalle.sigue":      "El controlador aceptó la orden, pero sigue en su lista",
	"bloqueo.detalle.no_se_sabe": "Se cortó a la mitad: no se sabe cómo quedó. Vuelve a leer la lista",
}

func (b *Bloqueos) cerrar(c ordenes.CambioWifi, fase, clave string, crudo error) {
	t := b.ahora().UTC()
	c.Fase, c.Paso, c.Fin, c.DuraS = fase, "", &t, 0
	if clave != "" {
		c.Detalle, c.Textos = detalleBloqueo[clave], textos.Textos{"detalle": textos.T(clave)}
	}
	if crudo != nil && c.Crudo == "" {
		c.Crudo = recortar(crudo.Error())
	}
	if err := b.recordar(c, true); err != nil { // sin disco, el final al menos queda en memoria
		b.log.Error("diario de bloqueos", "error", err)
		_ = b.recordar(c, false)
	}
}

func (b *Bloqueos) recordar(c ordenes.CambioWifi, escribir bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if escribir && b.c.Diario != "" {
		j, err := json.Marshal(c)
		if err != nil {
			return err
		}
		f, err := os.OpenFile(b.c.Diario, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		_, err = f.Write(append([]byte("\n"), append(j, '\n')...)) // un renglón partido por un corte no se lleva al siguiente
		if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
			return err
		}
	}
	if b.hechos[c.ID] == nil {
		if b.orden = append(b.orden, c.ID); len(b.orden) > maxEstados {
			delete(b.hechos, b.orden[0])
			b.orden = b.orden[1:]
		}
	}
	b.hechos[c.ID] = &c
	if b.curso = nil; c.Fase == ordenes.EnCurso {
		b.curso = &c
	}
	return nil
}

func (b *Bloqueos) leerDiario() error {
	if b.c.Diario == "" {
		return nil
	}
	f, err := os.Open(b.c.Diario)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	l := bufio.NewReaderSize(f, 64<<10) // un renglón bueno cabe de sobra: el crudo va recortado
	for fin := false; !fin; {
		r, err := l.ReadSlice('\n')
		largo := errors.Is(err, bufio.ErrBufferFull)
		for errors.Is(err, bufio.ErrBufferFull) { // uno larguísimo (dañado, o de otra versión) se salta entero
			_, err = l.ReadSlice('\n')
		}
		if fin = errors.Is(err, io.EOF); err != nil && !fin {
			return err
		}
		var c ordenes.CambioWifi
		if !largo && json.Unmarshal(bytes.Trim(r, "\x00 \r\n"), &c) == nil && c.ID != "" {
			_ = b.recordar(c, false)
		}
	}
	b.curso = nil
	for _, c := range b.hechos {
		if c.Fase == ordenes.EnCurso { // se cortó con el servicio
			x := *c
			x.Quedo = ordenes.QuedoNoSeSabe
			b.cerrar(x, ordenes.Revisar, "bloqueo.detalle.no_se_sabe", errors.New("el ejecutor se reinició a la mitad"))
		}
	}
	return nil
}

// recortar lo crudo a 4 KB, en un renglón y sin controles: va al diario y a la bitácora.
func recortar(t string) string {
	t = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' || r == utf8.RuneError {
			return ' '
		}
		return r
	}, t)
	for len(t) > maxCrudo {
		_, n := utf8.DecodeLastRuneInString(t)
		t = t[:len(t)-n]
	}
	return t
}

// RutaBloqueos es el diario, junto al de las acciones.
func RutaBloqueos(diario string) string { return filepath.Join(filepath.Dir(diario), "bloqueos.jsonl") }
