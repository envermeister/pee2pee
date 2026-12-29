package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/envermeister/pee2pee/internal/transfer"
)

// backend moves the files; tests replace it.
type backend struct {
	send    func(ctx context.Context, paths []string, text string, cfg transfer.Config, h transfer.Handler) (transfer.Result, error)
	receive func(ctx context.Context, in transfer.Invite, dir string, cfg transfer.Config, h transfer.Handler) (transfer.Result, error)
}

type page int

const (
	pageHome page = iota
	pageHistory
	pageSettings
	pageNearby
)

type direction string

const (
	sending   direction = "send"
	receiving direction = "receive"
)

// item is a file or folder chosen for sending.
type item struct {
	Path   string
	Name   string
	Size   int64
	Folder bool
	// Temporary says that Path is a copy, which the app deletes after use.
	Temporary bool
}

// question waits for the user's yes or no.
type question[T any] struct {
	about  T
	answer func(yes bool)
}

// outcome is how the last transfer ended.
type outcome struct {
	result transfer.Result
	err    error
}

// pinRequest asks for the PIN a LocalSend receiver wants.
type pinRequest struct {
	peer   string
	wrong  bool
	answer func(pin string, ok bool)
}

// app is the app's state. Its methods run on the app's goroutine, except where
// they say otherwise.
type app struct {
	cx      *core.Scope
	backend backend
	toaster *ui.Toaster

	settings *core.Persisted[settings]
	history  *core.Persisted[[]record]
	// relayPassword is kept in the system's secure store.
	relayPassword *core.Signal[string]

	page      *core.Signal[page]
	direction *core.Signal[direction]

	asText *core.Signal[bool]
	items  *core.Signal[[]item]
	// copying is while a folder is copied out of Android's storage.
	copying *core.Signal[bool]
	message *core.Signal[string]
	code    *core.Signal[string]
	codeErr *core.Signal[string]

	// The transfer that runs, or ran last. run counts them, so that what a
	// cancelled one still reports is left out.
	run      int
	cancel   context.CancelFunc
	ended    chan struct{}
	running  *core.Signal[bool]
	stage    *core.Signal[transfer.Stage]
	invite   *core.Signal[transfer.Invite]
	progress *core.Signal[transfer.Progress]
	offer    *core.Signal[*question[transfer.Offer]]
	words    *core.Signal[*question[[2]string]]
	pin      *core.Signal[*pinRequest]
	outcome  *core.Signal[*outcome]
	screen   *core.Memo[screen]
	nearby   *nearbyService
}

func newApp(cx *core.Scope, b backend) *app {
	cx.SetTheme(appTheme())
	// No System controls: macOS draws its switches in its own accent color.
	ui.SetAdapt(cx, ui.Adapt{Touch: ui.TouchAuto, Compact: ui.CompactAuto})
	a := &app{
		cx: cx, backend: b, toaster: ui.NewToaster(cx),
		settings:      core.NewPersisted(cx, "settings", settings{}, core.PersistOptions{}),
		history:       core.NewPersisted(cx, "history", []record(nil), core.PersistOptions{}),
		relayPassword: core.NewSignal(cx, ""),
		page:          core.NewSignal(cx, pageHome),
		direction:     core.NewSignal(cx, sending),
		asText:        core.NewSignal(cx, false),
		items:         core.NewSignalFunc(cx, []item(nil), slices.Equal[[]item]),
		copying:       core.NewSignal(cx, false),
		message:       core.NewSignal(cx, ""),
		code:          core.NewSignal(cx, ""),
		codeErr:       core.NewSignal(cx, ""),
		running:       core.NewSignal(cx, false),
		stage:         core.NewSignal(cx, transfer.StageConnecting),
		invite:        core.NewSignal(cx, transfer.Invite{}),
		progress:      core.NewSignal(cx, transfer.Progress{}),
		offer:         core.NewSignal[*question[transfer.Offer]](cx, nil),
		words:         core.NewSignal[*question[[2]string]](cx, nil),
		pin:           core.NewSignal[*pinRequest](cx, nil),
		outcome:       core.NewSignal[*outcome](cx, nil),
	}
	a.nearby = newNearby(a)
	a.screen = core.NewMemo(cx, a.currentScreen)
	if err := a.settings.Err(); err != nil {
		a.toastError("Your settings could not be read. Check them before you send, as hidden mode is now off", err)
	}
	a.loadRelayPassword()
	cx.Effect(func() {
		switch a.settings.Get().Appearance {
		case "light":
			cx.SetAppearance(core.AppearanceLight)
		case "dark":
			cx.SetAppearance(core.AppearanceDark)
		default:
			cx.SetAppearance(core.AppearanceSystem)
		}
	})
	// Leaving tells the other sides, and removes croc's temporary files.
	cx.OnExit(func(done func()) {
		stop := func() {
			a.nearby.stop()
			done()
		}
		if !a.running.GetUntracked() {
			go stop()
			return
		}
		a.cancel()
		ended := a.ended
		go func() {
			select {
			case <-ended:
			case <-time.After(2 * time.Second):
			}
			stop()
		}()
	})
	a.installMenu()
	a.keepRunning(cx)
	cx.OnBackPress(a.goBack)
	a.nearby.start()
	if a.phone() {
		go discardOld(cx.CacheDir())
	}
	return a
}

// config is how the next transfer connects.
func (a *app) config() transfer.Config {
	s := a.settings.GetUntracked()
	cache := a.cx.CacheDir()
	if cache == "" {
		cache = filepath.Join(os.TempDir(), "pee2pee")
	}
	return transfer.Config{
		Relay: s.Relay, RelayPassword: a.relayPassword.GetUntracked(),
		Hidden: s.Hidden, Proxy: s.proxy(), LocalOnly: s.LocalOnly && !a.phone(), Verify: s.Verify,
		CacheDir: cache,
	}
}

func (a *app) startSend() {
	if !a.canSend() {
		return
	}
	var paths []string
	var text string
	if a.asText.GetUntracked() {
		text = a.message.GetUntracked()
	} else {
		for _, it := range a.items.GetUntracked() {
			paths = append(paths, it.Path)
		}
	}
	if target := a.nearby.target.GetUntracked(); target != nil {
		items := a.items.GetUntracked()
		a.start(sending, func(ctx context.Context, h transfer.Handler) (transfer.Result, error) {
			return a.nearby.send(ctx, *target, items, text, h)
		})
		return
	}
	cfg := a.config()
	a.start(sending, func(ctx context.Context, h transfer.Handler) (transfer.Result, error) {
		return a.backend.send(ctx, paths, text, cfg, h)
	})
}

func (a *app) startReceive() {
	if a.running.GetUntracked() {
		return
	}
	in, err := transfer.ParseInvite(a.code.GetUntracked())
	if err != nil {
		a.codeErr.Set("That doesn't look like a code. It is usually three words, like apple-river-stone.")
		return
	}
	cfg, dir := a.config(), a.receiveDir()
	a.start(receiving, func(ctx context.Context, h transfer.Handler) (transfer.Result, error) {
		return a.backend.receive(ctx, in, dir, cfg, h)
	})
}

// start runs one side of a transfer in the background.
func (a *app) start(d direction, transferFiles func(context.Context, transfer.Handler) (transfer.Result, error)) {
	if a.running.GetUntracked() {
		return
	}
	a.run++
	run := a.run
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan struct{})
	a.cancel, a.ended = cancel, ended
	a.cx.Batch(func() {
		a.page.Set(pageHome)
		a.direction.Set(d)
		a.stage.Set(transfer.StageConnecting)
		a.invite.Set(transfer.Invite{})
		a.progress.Set(transfer.Progress{})
		a.pin.Set(nil)
		a.outcome.Set(nil)
		a.running.Set(true)
	})
	h := transfer.Handler{
		Invite:   func(in transfer.Invite) { a.post(run, func() { a.invite.Set(in) }) },
		Stage:    func(s transfer.Stage) { a.post(run, func() { a.stage.Set(s) }) },
		Progress: func(p transfer.Progress) { a.post(run, func() { a.progress.Set(p) }) },
		Offer: func(ctx context.Context, o transfer.Offer) bool {
			return ask(ctx, a, run, a.offer, o)
		},
		Verify: func(ctx context.Context, words [2]string) bool {
			return ask(ctx, a, run, a.words, words)
		},
		PIN: func(ctx context.Context, peer string, wrong bool) (string, bool) {
			return askPIN(ctx, a, run, peer, wrong)
		},
	}
	go func() {
		defer close(ended)
		defer cancel()
		res, err := transferFiles(ctx, h)
		a.post(run, func() { a.finish(d, res, err) })
	}()
}

// post runs fn on the app's goroutine unless another transfer has started. Any
// goroutine may call it.
func (a *app) post(run int, fn func()) {
	a.cx.Post(func() {
		if a.run == run {
			fn()
		}
	})
}

// ask shows a question and waits for its answer, on a transfer's goroutine.
func ask[T any](ctx context.Context, a *app, run int, shown *core.Signal[*question[T]], about T) bool {
	answers := make(chan bool, 1)
	q := &question[T]{about: about, answer: func(yes bool) {
		shown.Set(nil)
		select {
		case answers <- yes:
		default: // answered already
		}
	}}
	a.post(run, func() { shown.Set(q) })
	select {
	case yes := <-answers:
		return yes
	case <-ctx.Done():
		a.post(run, func() { shown.Set(nil) })
		return false
	}
}

// askPIN asks for a LocalSend receiver's PIN and waits on the transfer's
// goroutine, just as ask does for offers and word comparisons.
func askPIN(ctx context.Context, a *app, run int, peer string, wrong bool) (string, bool) {
	answers := make(chan pinAnswer, 1)
	q := &pinRequest{peer: peer, wrong: wrong, answer: func(pin string, ok bool) {
		a.pin.Set(nil)
		select {
		case answers <- pinAnswer{pin, ok}:
		default:
		}
	}}
	a.post(run, func() { a.pin.Set(q) })
	select {
	case answer := <-answers:
		return answer.pin, answer.ok
	case <-ctx.Done():
		a.post(run, func() { a.pin.Set(nil) })
		return "", false
	}
}

type pinAnswer struct {
	pin string
	ok  bool
}

func (a *app) finish(d direction, res transfer.Result, err error) {
	a.cx.Batch(func() {
		a.running.Set(false)
		a.offer.Set(nil)
		a.words.Set(nil)
		if err != nil {
			a.outcome.Set(&outcome{err: err})
			return
		}
		a.outcome.Set(&outcome{result: res})
		a.remember(d, res)
		if d == receiving {
			a.code.Set("")
			return
		}
		discard(a.items.GetUntracked())
		a.items.Set(nil)
		a.message.Set("")
	})
}

// stop cancels the transfer and goes back to where it was started from.
func (a *app) stop() {
	a.cancel()
	a.run++
	a.cx.Batch(func() {
		a.running.Set(false)
		a.offer.Set(nil)
		a.words.Set(nil)
		a.pin.Set(nil)
		a.outcome.Set(nil)
	})
}

func (a *app) toast(title string) {
	a.toaster.Show(ui.ToastContent{Type: ui.ToastInfo, Title: title})
}

func (a *app) toastError(title string, err error) {
	a.toaster.Show(ui.ToastContent{Type: ui.ToastError, Title: title, Description: err.Error()})
}
