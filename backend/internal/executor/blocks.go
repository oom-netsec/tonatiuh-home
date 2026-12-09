package executor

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

	"tonatiuh/backend/internal/controller"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/texts"
)

const (
	byHour         = 5 // bloqueos; desbloquear no cuenta
	blockLimit     = 2 * time.Minute
	blockLasts     = 30
	listCurrent    = time.Minute
	maxUntouchable = 200
	maxRaw         = 4 << 10
)

// ConfigWifi del controlador. Vacía = apagado.
type ConfigWifi struct {
	controller.Config
	Journal string // JSONL; vacío, solo en memoria
}

// Bloqueos en el Wi-Fi: lo único que se le escribe al controlador. Sin configurar no abre ninguna conexión.
type Blocks struct {
	c       ConfigWifi
	guard   *Guard
	network func(origin string) string
	log     *slog.Logger
	now     func() time.Time
	open    func(context.Context, controller.Config) (*controller.Session, error)

	turn     sync.Mutex // un cambio a la vez
	reads    sync.Mutex // una lectura a la vez
	mu       sync.Mutex
	list     []orders.Excluded
	readItem time.Time // de `lista`; cero = nunca
	look     time.Time // la última vez que se intentó
	bad      error     // cómo salió
	done     map[string]*orders.WifiChange
	order    []string
	progress *orders.WifiChange
	active   sync.WaitGroup
}

// NuevosBloqueos. Los que se cortaron a la mitad quedan por revisar: al arrancar no se escribe ni se lee nada del controlador.
func NewBlocks(c ConfigWifi, g *Guard, network func(string) string, log *slog.Logger, now func() time.Time) (*Blocks, error) {
	b := &Blocks{c: c, guard: g, network: network, log: log, now: now, open: controller.Open, done: map[string]*orders.WifiChange{}}
	return b, b.readJournal()
}

// Esperar a que termine lo que esté en curso.
func (b *Blocks) Wait() { b.active.Wait() }

func (b *Blocks) lacking() []string {
	l := b.c.Missing()
	if _, err := os.Stat(b.c.Untouchables()); err != nil { // que exista y no sirva es otra cosa: se dice
		l = append(l, "intocables")
	}
	return l
}

func notConfigured() error {
	return fault.NotAvailable("ejecutor", "Bloquear en el Wi-Fi no está configurado en el ejecutor").T("error.bloqueo.no_configurado").With(map[string]any{"motivo": "no_configurado"})
}

// intocables se relee cada vez: editarla no pide reiniciar. Vacía o con algo raro, no vale ninguna.
func (b *Blocks) untouchables() ([]orders.Untouchable, error) {
	f, err := os.Open(b.c.Untouchables())
	if err != nil {
		return nil, errors.New("no se puede leer")
	}
	defer f.Close()
	x := json.NewDecoder(io.LimitReader(f, 64<<10))
	x.DisallowUnknownFields()
	var l []orders.Untouchable
	if err := x.Decode(&l); err != nil {
		return nil, errors.New("no se entiende")
	}
	if _, err := x.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("no se entiende")
	}
	switch {
	case len(l) == 0:
		return nil, errors.New("está vacía")
	case len(l) > maxUntouchable:
		return nil, fmt.Errorf("pasa de %d", maxUntouchable)
	}
	for i := range l {
		l[i].Name, l[i].Why = strings.TrimSpace(l[i].Name), strings.TrimSpace(l[i].Why)
		l[i].MAC = reading.MAC(l[i].MAC)
		if l[i].MAC == "" || l[i].Why == "" || utf8.RuneCountInString(l[i].Why) > 100 || utf8.RuneCountInString(l[i].Name) > 60 || strings.IndexFunc(l[i].Name+l[i].Why, unicode.IsControl) >= 0 || slices.ContainsFunc(l[:i], func(x orders.Untouchable) bool { return x.MAC == l[i].MAC }) {
			return nil, fmt.Errorf("renglón %d inválido", i+1)
		}
	}
	return l, nil
}

func noUntouchables(err error) error {
	return fault.NotAvailable("ejecutor", "La lista de intocables no sirve (%v): no se toca nada", err).T("error.bloqueo.intocables", "motivo", err.Error()).With(map[string]any{"motivo": "intocables"})
}

// estadoDe un error del controlador.
func stateOf(err error) string {
	switch {
	case err == nil:
		return orders.ReadyWifi
	case errors.Is(err, controller.ErrFingerprint):
		return orders.FingerprintWifi
	case errors.Is(err, controller.ErrKey):
		return orders.KeyWifi
	case errors.Is(err, controller.ErrRejects):
		return orders.RejectsWifi
	case errors.Is(err, controller.ErrUnreadable):
		return orders.UnreadableWifi
	}
	return orders.NotAnswersWifi
}

// delControlador lo dice para una persona, sin lo crudo.
func fromController(err error) *fault.Failed {
	switch stateOf(err) {
	case orders.FingerprintWifi:
		return fault.Device("La huella SSH del controlador no es la guardada: no se le manda nada").T("error.controlador.huella").With(map[string]any{"motivo": "huella"})
	case orders.KeyWifi:
		return fault.Device("El controlador no aceptó la llave de Tonatiuh").T("error.controlador.llave")
	case orders.RejectsWifi:
		return fault.Device("El controlador rechazó la orden").T("error.controlador.rechaza")
	case orders.UnreadableWifi:
		return fault.Device("El controlador contestó algo que Tonatiuh no reconoce").T("error.controlador.ilegible")
	}
	return fault.Device("El controlador Wi-Fi no contesta").T("error.controlador.no_contesta")
}

func (b *Blocks) set(l []orders.Excluded, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := b.now()
	b.look, b.bad = t, err
	if err == nil {
		b.list, b.readItem = l, t
	}
}

// mirar la lista: a lo más una sesión por minuto (también si la última salió mal o si el PIN es malo), y nunca mientras corre un cambio.
func (b *Blocks) watch(ctx context.Context) ([]orders.Excluded, error) {
	b.reads.Lock()
	defer b.reads.Unlock()
	b.mu.Lock()
	ago := b.now().Sub(b.look)
	l, bad, ok := b.list, b.bad, !b.look.IsZero() && ago >= 0 && ago < listCurrent
	progress, never := b.progress != nil, b.readItem.IsZero() && b.bad == nil
	b.mu.Unlock()
	if ok || progress && !never {
		return l, bad
	}
	if progress {
		return nil, controller.ErrNotAnswers
	}
	ctx, end := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer end()
	s, err := b.open(ctx, b.c.Config)
	if err == nil {
		l, err = s.Read(ctx)
		s.Close()
	}
	if err != nil {
		b.log.Warn("lista del controlador Wi-Fi", "error", err)
	}
	b.set(l, err)
	return l, err
}

// Ver lo que hay, sin cambiar nada. Sin leer, nada más si está puesto.
func (b *Blocks) View(ctx context.Context, read bool) orders.Wifi {
	r := orders.Wifi{State: orders.NotConfiguredWifi, Missing: b.lacking(), Max: byHour}
	if l, err := b.untouchables(); err == nil {
		r.Untouchables = &l
	} else if !slices.Contains(r.Missing, "intocables") {
		r.NotReason = err.Error()
	}
	if len(r.Missing) == 0 {
		r.State = orders.ReadyWifi
		if read {
			_, err := b.watch(ctx)
			r.State = stateOf(err)
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(r.Missing) == 0 && !b.readItem.IsZero() {
		t, l := b.readItem.UTC(), slices.Clone(b.list)
		r.Read, r.Excluded = &t, &l
	}
	n, free := b.remain()
	r.Remain, r.Free = &n, free
	if b.progress != nil {
		c := *b.progress
		r.InProgress = &c
	}
	return r
}

// quedan bloqueos en esta hora, y si ninguno, cuándo. Con el candado.
func (b *Blocks) remain() (int, *time.Time) {
	var l []time.Time
	for _, c := range b.done {
		if c.Action == orders.BlockClient && b.now().Sub(c.Start) < time.Hour { // uno «del futuro» (la hora regresó) también cuenta
			l = append(l, c.Start)
		}
	}
	if len(l) < byHour {
		return byHour - len(l), nil
	}
	slices.SortFunc(l, func(a, b time.Time) int { return b.Compare(a) })
	t := l[byHour-1].Add(time.Hour).UTC()
	return 0, &t
}

// validar lo que se sabe sin el PIN.
func (b *Blocks) validate(ctx context.Context, or orders.Block) error {
	if len(b.lacking()) > 0 { // sin controlador no hay nada que cuidar: se dice primero (0.1, de fábrica)
		return notConfigured()
	}
	if b.network(or.Origin) == "" {
		return fault.Forbidden("origen", "Solo desde la red de la casa o la VPN").T("error.accion.origen")
	}
	if or.Action != orders.BlockClient && or.Action != orders.Unblock {
		return fault.Invalid("accion", "Acción desconocida").T("error.accion.desconocida")
	}
	if controller.Point(or.MAC) == "" {
		return fault.Invalid("mac", "Esa MAC no es de un solo aparato: no se puede bloquear").T("error.bloqueo.mac")
	}
	if or.Action == orders.BlockClient {
		if err := b.touchable(or.MAC); err != nil {
			return err
		}
	}
	l, err := b.watch(ctx)
	if err != nil {
		return fromController(err)
	}
	if err := inList(l, or.Action, or.MAC); err != nil {
		return err
	}
	if or.Action == orders.BlockClient {
		b.mu.Lock()
		n, free := b.remain()
		b.mu.Unlock()
		if n == 0 {
			f := fault.TooMany("A lo más %d bloqueos por hora; el siguiente, desde %s", byHour, free.Format(time.RFC3339)).T("error.bloqueo.tope", "n", byHour, "libre", *free)
			f.Code = "tope"
			return f
		}
	}
	switch {
	case or.Confirmed:
		return nil
	case or.Action == orders.BlockClient:
		return fault.ConfirmMissing("Confirma que es %s: se queda sin este Wi-Fi", or.MAC).T("error.bloqueo.confirmar", "mac", or.MAC)
	}
	return fault.ConfirmMissing("Confirma que es %s: podrá volver a entrar", or.MAC).T("error.bloqueo.confirmar_quitar", "mac", or.MAC)
}

func (b *Blocks) touchable(mac string) error {
	l, err := b.untouchables()
	if err != nil {
		b.log.Error("lista de intocables", "error", err)
		return noUntouchables(err)
	}
	if i := slices.IndexFunc(l, func(x orders.Untouchable) bool { return x.MAC == mac }); i >= 0 {
		n := cmp.Or(l[i].Name, l[i].Why) // Release escribe solo el porqué; el nombre lo pone el núcleo con el inventario
		return fault.Forbidden("intocable", "«%s» (%s) es intocable: no se bloquea", n, mac).T("error.bloqueo.intocable", "mac", mac, "nombre", n)
	}
	return nil
}

// enLista: si lo que se pide tiene sentido con lo que hay.
func inList(l []orders.Excluded, action, mac string) error {
	i := slices.IndexFunc(l, func(x orders.Excluded) bool { return x.MAC == mac })
	switch {
	case action == orders.BlockClient && i >= 0 && l[i].Type != orders.ControllerWifi: // a la que excluyó él por un rato sí se le pone la de a mano
		return fault.Conflict("ya", "%s ya está bloqueada", mac).T("error.bloqueo.ya", "mac", mac)
	case action == orders.BlockClient:
		return nil
	case i < 0:
		return fault.Conflict("no_esta", "%s no está en la lista del controlador", mac).T("error.bloqueo.no_esta", "mac", mac)
	case l[i].Type == orders.ControllerWifi:
		return fault.Conflict("del_controlador", "La excluyó el controlador por su cuenta: él la quita").T("error.bloqueo.del_controlador")
	case l[i].Type != orders.HandToWifi:
		return fault.Conflict("no_reconoce", "No se sabe por qué está excluida: quítala en el controlador").T("error.bloqueo.no_reconoce")
	}
	return nil
}

// Cambiar acepta uno (o dice por qué no) y lo corre aparte.
func (b *Blocks) Change(ctx context.Context, or orders.Block) (orders.WifiChange, error) {
	nothing := orders.WifiChange{}
	if !ids.Valid(or.ID) {
		return nothing, fault.Invalid("id", "Falta el identificador de la acción").T("error.accion.falta_id")
	}
	if err := b.validate(ctx, or); err != nil {
		return nothing, err
	}
	if err := b.guard.Verify(or.PIN); err != nil {
		return nothing, err
	}
	if ctx.Err() != nil { // quien pidió ya no espera
		return nothing, fault.NotAvailable("ejecutor", "El ejecutor no contesta").T("error.ejecutor.no_contesta")
	}
	if !b.turn.TryLock() {
		return nothing, fault.Conflict("ocupado", "Hay otro bloqueo en curso: vuelve a intentarlo").T("error.bloqueo.ocupado")
	}
	b.mu.Lock()
	n, free := b.remain() // otra vez, ya con el turno: dos a la vez no pasan del tope
	repeated := b.done[or.ID] != nil
	b.mu.Unlock()
	if or.Action == orders.BlockClient && n == 0 {
		b.turn.Unlock()
		f := fault.TooMany("A lo más %d bloqueos por hora; el siguiente, desde %s", byHour, free.Format(time.RFC3339)).T("error.bloqueo.tope", "n", byHour, "libre", *free)
		f.Code = "tope"
		return nothing, f
	}
	if repeated {
		b.turn.Unlock()
		return nothing, fault.Invalid("id", "Falta el identificador de la acción").T("error.accion.falta_id")
	}
	c := orders.WifiChange{ID: or.ID, Action: or.Action, MAC: or.MAC, Phase: orders.InProgress, Start: b.now().UTC(), LastsS: blockLasts}
	if err := b.remember(c, true); err != nil {
		b.turn.Unlock()
		b.log.Error("diario de bloqueos", "error", err)
		return nothing, fault.NotAvailable("ejecutor", "No se pudo anotar la acción: no se hizo nada").T("error.ejecutor.sin_anotar").With(map[string]any{"motivo": "diario"})
	}
	b.active.Go(func() {
		defer b.turn.Unlock()
		x, end := context.WithTimeout(context.WithoutCancel(ctx), blockLimit)
		defer end()
		b.run(x, c)
	})
	return c, nil
}

// Estado de un cambio.
func (b *Blocks) State(id string) (orders.WifiChange, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if c := b.done[id]; c != nil {
		return *c, nil
	}
	return orders.WifiChange{}, fault.NotFound("Ese cambio no existe").T("error.bloqueo.no_existe")
}

func (b *Blocks) step(c *orders.WifiChange, p string) {
	c.Step = p
	_ = b.remember(*c, false)
}

func (b *Blocks) run(ctx context.Context, c orders.WifiChange) {
	defer func() {
		if x := recover(); x != nil { // ningún intento se queda sin final
			b.log.Error("bloqueo interrumpido", "error", fmt.Sprint(x))
			c.Remained = orders.StayedUnknownKnows
			b.closeFn(c, orders.Review, "bloqueo.detalle.no_se_sabe", nil)
		}
	}()
	bad := func(err error) { // sin haber mandado nada que cambie algo
		f := fault.De(err)
		if f == nil {
			f = fromController(err)
		}
		c.Detail, c.Texts = f.Message, texts.Texts{"detalle": *f.Text}
		b.closeFn(c, orders.Failed, "", err)
	}
	b.step(&c, "conectando")
	c.Remained, c.Session = orders.StayedUnknownKnows, "no_aplica"
	s, err := b.open(ctx, b.c.Config)
	if err != nil {
		b.set(nil, err)
		bad(err)
		return
	}
	defer func() { s.Close() }()
	l, err := s.Read(ctx)
	b.set(l, err)
	if err == nil {
		c.Remained = remained(l, c.MAC)
		err = inList(l, c.Action, c.MAC)
	}
	if err == nil && c.Action == orders.BlockClient {
		err = b.touchable(c.MAC) // pudo agregarse mientras tanto
	}
	if err != nil {
		bad(err)
		return
	}
	b.step(&c, "escribiendo")
	if c.Action == orders.BlockClient {
		err = s.BlockClient(ctx, c.MAC, orders.Brand(c.ID))
	} else {
		err = s.Unblock(ctx, c.MAC)
	}
	if err != nil && !s.Wrote {
		bad(err)
		return
	}
	write := err
	if err == nil && c.Action == orders.BlockClient {
		b.step(&c, "sacando")
		c.Session = "se_pidio"
		if err := s.Eject(ctx, c.MAC); err != nil {
			c.Session = "no_se_pudo"
			c.Raw = trim(err.Error())
		}
	}
	b.step(&c, "leyendo")
	l, err = s.Read(ctx)
	if err != nil { // se cortó: se vuelve a leer, una vez. Nunca se repite lo escrito
		s.Close()
		var other *controller.Session
		if other, err = b.open(ctx, b.c.Config); err == nil {
			s = other
			l, err = s.Read(ctx)
		}
	}
	b.set(l, err)
	if err != nil {
		c.Remained = orders.StayedUnknownKnows
		b.closeFn(c, orders.Review, "bloqueo.detalle.no_se_sabe", errors.Join(write, err))
		return
	}
	c.Remained = remained(l, c.MAC)
	switch {
	case c.Action == orders.BlockClient && c.Remained == orders.StayedBlocked && c.Session != "se_pidio":
		c.Session = "no_se_pudo"
		b.closeFn(c, orders.Done, "bloqueo.detalle.sin_sacar", write)
	case c.Action == orders.BlockClient && c.Remained == orders.StayedBlocked:
		b.closeFn(c, orders.Done, "bloqueo.detalle.bloqueado", nil)
	case c.Action == orders.Unblock && c.Remained == orders.StayedFree:
		b.closeFn(c, orders.Done, "bloqueo.detalle.libre", write)
	case c.Remained == orders.StayedUnknownKnows:
		b.closeFn(c, orders.Review, "bloqueo.detalle.no_se_sabe", write)
	case write != nil:
		bad(write)
	case c.Action == orders.BlockClient:
		b.closeFn(c, orders.Failed, "bloqueo.detalle.no_quedo", nil)
	default:
		b.closeFn(c, orders.Failed, "bloqueo.detalle.sigue", nil)
	}
}

// quedo según la lista. La que excluyó el controlador por un rato no cuenta como bloqueada.
func remained(l []orders.Excluded, mac string) string {
	i := slices.IndexFunc(l, func(x orders.Excluded) bool { return x.MAC == mac })
	switch {
	case i < 0 || l[i].Type == orders.ControllerWifi:
		return orders.StayedFree
	case l[i].Type == orders.HandToWifi:
		return orders.StayedBlocked
	}
	return orders.StayedUnknownKnows
}

var blockDetail = map[string]string{
	"bloqueo.detalle.bloqueado":  "Bloqueado: está en la lista del controlador",
	"bloqueo.detalle.sin_sacar":  "Bloqueado, pero no se le pudo pedir que lo sacara: puede seguir conectado",
	"bloqueo.detalle.libre":      "Desbloqueado: ya no está en la lista del controlador",
	"bloqueo.detalle.no_quedo":   "El controlador aceptó la orden, pero no quedó en su lista",
	"bloqueo.detalle.sigue":      "El controlador aceptó la orden, pero sigue en su lista",
	"bloqueo.detalle.no_se_sabe": "Se cortó a la mitad: no se sabe cómo quedó. Vuelve a leer la lista",
}

func (b *Blocks) closeFn(c orders.WifiChange, phase, keyName string, raw error) {
	t := b.now().UTC()
	c.Phase, c.Step, c.End, c.LastsS = phase, "", &t, 0
	if keyName != "" {
		c.Detail, c.Texts = blockDetail[keyName], texts.Texts{"detalle": texts.T(keyName)}
	}
	if raw != nil && c.Raw == "" {
		c.Raw = trim(raw.Error())
	}
	if err := b.remember(c, true); err != nil { // sin disco, el final al menos queda en memoria
		b.log.Error("diario de bloqueos", "error", err)
		_ = b.remember(c, false)
	}
}

func (b *Blocks) remember(c orders.WifiChange, write bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if write && b.c.Journal != "" {
		j, err := json.Marshal(c)
		if err != nil {
			return err
		}
		f, err := os.OpenFile(b.c.Journal, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		_, err = f.Write(append([]byte("\n"), append(j, '\n')...)) // un renglón partido por un corte no se lleva al siguiente
		if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
			return err
		}
	}
	if b.done[c.ID] == nil {
		if b.order = append(b.order, c.ID); len(b.order) > maxStates {
			delete(b.done, b.order[0])
			b.order = b.order[1:]
		}
	}
	b.done[c.ID] = &c
	if b.progress = nil; c.Phase == orders.InProgress {
		b.progress = &c
	}
	return nil
}

func (b *Blocks) readJournal() error {
	if b.c.Journal == "" {
		return nil
	}
	f, err := os.Open(b.c.Journal)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	l := bufio.NewReaderSize(f, 64<<10) // un renglón bueno cabe de sobra: el crudo va recortado
	for end := false; !end; {
		r, err := l.ReadSlice('\n')
		length := errors.Is(err, bufio.ErrBufferFull)
		for errors.Is(err, bufio.ErrBufferFull) { // uno larguísimo (dañado, o de otra versión) se salta entero
			_, err = l.ReadSlice('\n')
		}
		if end = errors.Is(err, io.EOF); err != nil && !end {
			return err
		}
		var c orders.WifiChange
		if !length && json.Unmarshal(bytes.Trim(r, "\x00 \r\n"), &c) == nil && c.ID != "" {
			_ = b.remember(c, false)
		}
	}
	b.progress = nil
	for _, c := range b.done {
		if c.Phase == orders.InProgress { // se cortó con el servicio
			x := *c
			x.Remained = orders.StayedUnknownKnows
			b.closeFn(x, orders.Review, "bloqueo.detalle.no_se_sabe", errors.New("el ejecutor se reinició a la mitad"))
		}
	}
	return nil
}

// recortar lo crudo a 4 KB, en un renglón y sin controles: va al diario y a la bitácora.
func trim(t string) string {
	t = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' || r == utf8.RuneError {
			return ' '
		}
		return r
	}, t)
	for len(t) > maxRaw {
		_, n := utf8.DecodeLastRuneInString(t)
		t = t[:len(t)-n]
	}
	return t
}

// RutaBloqueos es el diario, junto al de las acciones.
func BlocksPath(journal string) string { return filepath.Join(filepath.Dir(journal), "bloqueos.jsonl") }
