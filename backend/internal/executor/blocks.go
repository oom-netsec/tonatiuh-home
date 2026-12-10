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
	byHour         = 5 // blocks; unblocking does not count
	blockLimit     = 2 * time.Minute
	blockLasts     = 30
	listCurrent    = time.Minute
	maxUntouchable = 200
	maxRaw         = 4 << 10
)

// ConfigWifi of the controller. Empty = off.
type ConfigWifi struct {
	controller.Config
	Journal string // JSONL; empty, memory only
}

// Blocks on the Wi-Fi: the only thing written to the controller. Unconfigured, it opens no connection.
type Blocks struct {
	c       ConfigWifi
	guard   *Guard
	network func(origin string) string
	log     *slog.Logger
	now     func() time.Time
	open    func(context.Context, controller.Config) (*controller.Session, error)

	turn     sync.Mutex // one change at a time
	reads    sync.Mutex // one read at a time
	mu       sync.Mutex
	list     []orders.Excluded
	readItem time.Time // of `list`; zero = never
	look     time.Time // the last time it was tried
	bad      error     // how it went
	done     map[string]*orders.WifiChange
	order    []string
	progress *orders.WifiChange
	active   sync.WaitGroup
}

// NewBlocks. Those cut off halfway are left for review: at startup nothing is written to or read from the controller.
func NewBlocks(c ConfigWifi, g *Guard, network func(string) string, log *slog.Logger, now func() time.Time) (*Blocks, error) {
	b := &Blocks{c: c, guard: g, network: network, log: log, now: now, open: controller.Open, done: map[string]*orders.WifiChange{}}
	return b, b.readJournal()
}

// Wait for whatever is in progress to finish.
func (b *Blocks) Wait() { b.active.Wait() }

func (b *Blocks) lacking() []string {
	l := b.c.Missing()
	if _, err := os.Stat(b.c.Untouchables()); err != nil { // existing but unusable is something else: it is reported
		l = append(l, "untouchables")
	}
	return l
}

func notConfigured() error {
	return fault.NotAvailable("executor", "Wi-Fi blocking is not configured on the executor").T("error.block.not_configured").Con(map[string]any{"reason": "not_configured"})
}

// untouchables is reread every time: editing it needs no restart. Empty or with something odd, none count.
func (b *Blocks) untouchables() ([]orders.Untouchable, error) {
	f, err := os.Open(b.c.Untouchables())
	if err != nil {
		return nil, errors.New("it cannot be read")
	}
	defer f.Close()
	x := json.NewDecoder(io.LimitReader(f, 64<<10))
	x.DisallowUnknownFields()
	var l []orders.Untouchable
	if err := x.Decode(&l); err != nil {
		return nil, errors.New("it cannot be understood")
	}
	if _, err := x.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("it cannot be understood")
	}
	switch {
	case len(l) == 0:
		return nil, errors.New("it is empty")
	case len(l) > maxUntouchable:
		return nil, fmt.Errorf("more than %d", maxUntouchable)
	}
	for i := range l {
		l[i].Name, l[i].Why = strings.TrimSpace(l[i].Name), strings.TrimSpace(l[i].Why)
		l[i].MAC = reading.MAC(l[i].MAC)
		if l[i].MAC == "" || l[i].Why == "" || utf8.RuneCountInString(l[i].Why) > 100 || utf8.RuneCountInString(l[i].Name) > 60 || strings.IndexFunc(l[i].Name+l[i].Why, unicode.IsControl) >= 0 || slices.ContainsFunc(l[:i], func(x orders.Untouchable) bool { return x.MAC == l[i].MAC }) {
			return nil, fmt.Errorf("line %d is invalid", i+1)
		}
	}
	return l, nil
}

func noUntouchables(err error) error {
	return fault.NotAvailable("executor", "The untouchables list is unusable (%v): nothing is touched", err).T("error.block.untouchables", "reason", err.Error()).Con(map[string]any{"reason": "untouchables"})
}

// stateOf a controller error.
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

// fromController says it for a person, without the raw part.
func fromController(err error) *fault.Failed {
	switch stateOf(err) {
	case orders.FingerprintWifi:
		return fault.Device("The controller's SSH fingerprint is not the saved one: nothing is sent to it").T("error.controller.fingerprint").Con(map[string]any{"reason": "fingerprint"})
	case orders.KeyWifi:
		return fault.Device("The controller did not accept Tonatiuh's key").T("error.controller.key")
	case orders.RejectsWifi:
		return fault.Device("The controller rejected the command").T("error.controller.rejects")
	case orders.UnreadableWifi:
		return fault.Device("The controller answered something Tonatiuh does not recognize").T("error.controller.unreadable")
	}
	return fault.Device("The Wi-Fi controller is not answering").T("error.controller.not_answering")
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

// watch the list: at most one session per minute (also if the last one failed or the PIN is wrong), and never while a change runs.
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
		b.log.Warn("Wi-Fi controller list", "error", err)
	}
	b.set(l, err)
	return l, err
}

// View what there is, without changing anything. Without reading, only whether it is set up.
func (b *Blocks) View(ctx context.Context, read bool) orders.Wifi {
	r := orders.Wifi{State: orders.NotConfiguredWifi, Missing: b.lacking(), Max: byHour}
	if l, err := b.untouchables(); err == nil {
		r.Untouchables = &l
	} else if !slices.Contains(r.Missing, "untouchables") {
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

// remain: blocks left this hour, and if none, when. With the lock held.
func (b *Blocks) remain() (int, *time.Time) {
	var l []time.Time
	for _, c := range b.done {
		if c.Action == orders.BlockClient && b.now().Sub(c.Start) < time.Hour { // one "from the future" (the clock went back) also counts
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

// validate what is known without the PIN.
func (b *Blocks) validate(ctx context.Context, o orders.Block) error {
	if len(b.lacking()) > 0 { // without a controller there is nothing to guard: say so first (0.1, factory default)
		return notConfigured()
	}
	if b.network(o.Origin) == "" {
		return fault.Forbidden("origin", "Only from the home network or the VPN").T("error.action.origin")
	}
	if o.Action != orders.BlockClient && o.Action != orders.Unblock {
		return fault.Invalid("action", "Unknown action").T("error.action.unknown")
	}
	if controller.Point(o.MAC) == "" {
		return fault.Invalid("mac", "That MAC does not belong to a single device: it cannot be blocked").T("error.block.mac")
	}
	if o.Action == orders.BlockClient {
		if err := b.touchable(o.MAC); err != nil {
			return err
		}
	}
	l, err := b.watch(ctx)
	if err != nil {
		return fromController(err)
	}
	if err := inList(l, o.Action, o.MAC); err != nil {
		return err
	}
	if o.Action == orders.BlockClient {
		b.mu.Lock()
		n, free := b.remain()
		b.mu.Unlock()
		if n == 0 {
			f := fault.TooMany("At most %d blocks per hour; next one from %s", byHour, free.Format(time.RFC3339)).T("error.block.limit", "n", byHour, "free", *free)
			f.Code = "limit"
			return f
		}
	}
	switch {
	case o.Confirmed:
		return nil
	case o.Action == orders.BlockClient:
		return fault.ConfirmMissing("Confirm it is %s: it will lose this Wi-Fi", o.MAC).T("error.block.confirm", "mac", o.MAC)
	}
	return fault.ConfirmMissing("Confirm it is %s: it will be able to join again", o.MAC).T("error.block.confirm_remove", "mac", o.MAC)
}

func (b *Blocks) touchable(mac string) error {
	l, err := b.untouchables()
	if err != nil {
		b.log.Error("untouchables list", "error", err)
		return noUntouchables(err)
	}
	if i := slices.IndexFunc(l, func(x orders.Untouchable) bool { return x.MAC == mac }); i >= 0 {
		n := cmp.Or(l[i].Name, l[i].Why) // Release writes only the reason; the core adds the name from the inventory
		return fault.Forbidden("untouchable", "“%s” (%s) is untouchable: it cannot be blocked", n, mac).T("error.block.untouchable", "mac", mac, "name", n)
	}
	return nil
}

// inList: whether the request makes sense with what is there.
func inList(l []orders.Excluded, action, mac string) error {
	i := slices.IndexFunc(l, func(x orders.Excluded) bool { return x.MAC == mac })
	switch {
	case action == orders.BlockClient && i >= 0 && l[i].Type != orders.ControllerWifi: // one it excluded for a while can still get the manual one
		return fault.Conflict("already", "%s is already blocked", mac).T("error.block.already", "mac", mac)
	case action == orders.BlockClient:
		return nil
	case i < 0:
		return fault.Conflict("absent", "%s is not on the controller's list", mac).T("error.block.absent", "mac", mac)
	case l[i].Type == orders.ControllerWifi:
		return fault.Conflict("from_controller", "The controller excluded it on its own: the controller will lift it").T("error.block.from_controller")
	case l[i].Type != orders.HandToWifi:
		return fault.Conflict("not_recognized", "It is not known why it is excluded: remove it on the controller").T("error.block.not_recognized")
	}
	return nil
}

// Change accepts one (or says why not) and runs it apart.
func (b *Blocks) Change(ctx context.Context, o orders.Block) (orders.WifiChange, error) {
	nothing := orders.WifiChange{}
	if !ids.Valid(o.ID) {
		return nothing, fault.Invalid("id", "Action ID missing").T("error.action.missing_id")
	}
	if err := b.validate(ctx, o); err != nil {
		return nothing, err
	}
	if err := b.guard.Verify(o.PIN); err != nil {
		return nothing, err
	}
	if ctx.Err() != nil { // the requester no longer waits
		return nothing, fault.NotAvailable("executor", "The executor isn't responding").T("error.executor.not_answering")
	}
	if !b.turn.TryLock() {
		return nothing, fault.Conflict("busy", "Another block is in progress: try again").T("error.block.busy")
	}
	b.mu.Lock()
	n, free := b.remain() // again, now holding the turn: two at once cannot exceed the limit
	repeated := b.done[o.ID] != nil
	b.mu.Unlock()
	if o.Action == orders.BlockClient && n == 0 {
		b.turn.Unlock()
		f := fault.TooMany("At most %d blocks per hour; next one from %s", byHour, free.Format(time.RFC3339)).T("error.block.limit", "n", byHour, "free", *free)
		f.Code = "limit"
		return nothing, f
	}
	if repeated {
		b.turn.Unlock()
		return nothing, fault.Invalid("id", "Action ID missing").T("error.action.missing_id")
	}
	c := orders.WifiChange{ID: o.ID, Action: o.Action, MAC: o.MAC, Phase: orders.InProgress, Start: b.now().UTC(), LastsS: blockLasts}
	if err := b.remember(c, true); err != nil {
		b.turn.Unlock()
		b.log.Error("blocks journal", "error", err)
		return nothing, fault.NotAvailable("executor", "The action couldn't be recorded: nothing was done").T("error.executor.not_recorded").Con(map[string]any{"reason": "journal"})
	}
	b.active.Go(func() {
		defer b.turn.Unlock()
		x, end := context.WithTimeout(context.WithoutCancel(ctx), blockLimit)
		defer end()
		b.run(x, c)
	})
	return c, nil
}

// State of a change.
func (b *Blocks) State(id string) (orders.WifiChange, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if c := b.done[id]; c != nil {
		return *c, nil
	}
	return orders.WifiChange{}, fault.NotFound("That change does not exist").T("error.block.not_found")
}

func (b *Blocks) step(c *orders.WifiChange, p string) {
	c.Step = p
	_ = b.remember(*c, false)
}

func (b *Blocks) run(ctx context.Context, c orders.WifiChange) {
	defer func() {
		if x := recover(); x != nil { // no attempt is left without an outcome
			b.log.Error("block interrupted", "error", fmt.Sprint(x))
			c.Remained = orders.StayedUnknownKnows
			b.closeFn(c, orders.Review, "block.detail.unknown", nil)
		}
	}()
	bad := func(err error) { // without having sent anything that changes something
		f := fault.From(err)
		if f == nil {
			f = fromController(err)
		}
		c.Detail, c.Texts = f.Message, texts.Texts{"detail": *f.Text}
		b.closeFn(c, orders.Failed, "", err)
	}
	b.step(&c, "connecting")
	c.Remained, c.Session = orders.StayedUnknownKnows, "not_applicable"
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
		err = b.touchable(c.MAC) // it may have been added in the meantime
	}
	if err != nil {
		bad(err)
		return
	}
	b.step(&c, "writing")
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
		b.step(&c, "ejecting")
		c.Session = "requested"
		if err := s.Eject(ctx, c.MAC); err != nil {
			c.Session = "failed"
			c.Raw = trim(err.Error())
		}
	}
	b.step(&c, "reading")
	l, err = s.Read(ctx)
	if err != nil { // it was cut off: read again, once. What was written is never repeated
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
		b.closeFn(c, orders.Review, "block.detail.unknown", errors.Join(write, err))
		return
	}
	c.Remained = remained(l, c.MAC)
	switch {
	case c.Action == orders.BlockClient && c.Remained == orders.StayedBlocked && c.Session != "requested":
		c.Session = "failed"
		b.closeFn(c, orders.Done, "block.detail.not_dropped", write)
	case c.Action == orders.BlockClient && c.Remained == orders.StayedBlocked:
		b.closeFn(c, orders.Done, "block.detail.blocked", nil)
	case c.Action == orders.Unblock && c.Remained == orders.StayedFree:
		b.closeFn(c, orders.Done, "block.detail.free", write)
	case c.Remained == orders.StayedUnknownKnows:
		b.closeFn(c, orders.Review, "block.detail.unknown", write)
	case write != nil:
		bad(write)
	case c.Action == orders.BlockClient:
		b.closeFn(c, orders.Failed, "block.detail.not_applied", nil)
	default:
		b.closeFn(c, orders.Failed, "block.detail.still_there", nil)
	}
}

// remained according to the list. One the controller excluded for a while does not count as blocked.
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
	"block.detail.blocked":     "Blocked: it is on the controller's list",
	"block.detail.not_dropped": "Blocked, but the controller could not be asked to drop it: it may still be connected",
	"block.detail.free":        "Unblocked: it is no longer on the controller's list",
	"block.detail.not_applied": "The controller accepted the command, but it did not stay on its list",
	"block.detail.still_there": "The controller accepted the command, but it is still on its list",
	"block.detail.unknown":     "It was cut halfway: the result is unknown. Read the list again",
}

func (b *Blocks) closeFn(c orders.WifiChange, phase, keyName string, raw error) {
	t := b.now().UTC()
	c.Phase, c.Step, c.End, c.LastsS = phase, "", &t, 0
	if keyName != "" {
		c.Detail, c.Texts = blockDetail[keyName], texts.Texts{"detail": texts.T(keyName)}
	}
	if raw != nil && c.Raw == "" {
		c.Raw = trim(raw.Error())
	}
	if err := b.remember(c, true); err != nil { // without disk, the outcome at least stays in memory
		b.log.Error("blocks journal", "error", err)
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
		_, err = f.Write(append([]byte("\n"), append(j, '\n')...)) // a line broken by a power cut does not spill into the next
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
	l := bufio.NewReaderSize(f, 64<<10) // a good line fits easily: the raw part is trimmed
	for end := false; !end; {
		r, err := l.ReadSlice('\n')
		length := errors.Is(err, bufio.ErrBufferFull)
		for errors.Is(err, bufio.ErrBufferFull) { // a very long one (damaged, or from another version) is skipped whole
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
		if c.Phase == orders.InProgress { // it was cut off with the service
			x := *c
			x.Remained = orders.StayedUnknownKnows
			b.closeFn(x, orders.Review, "block.detail.unknown", errors.New("the executor restarted halfway"))
		}
	}
	return nil
}

// trim the raw part to 4 KB, on one line and without control characters: it goes to the journal and the audit log.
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

// BlocksPath is the journal, next to the actions one.
func BlocksPath(journal string) string { return filepath.Join(filepath.Dir(journal), "blocks.jsonl") }
