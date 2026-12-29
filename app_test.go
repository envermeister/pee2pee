package main

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/envermeister/pee2pee/internal/transfer"
)

// TestMain gives the platform the main thread under nsgo test -target.
func TestMain(m *testing.M) { nsgotest.Main(m) }

const wait = 5 * time.Second

// call is one transfer the app asked for, which the test plays the engine of.
type call struct {
	ctx    context.Context
	paths  []string
	text   string
	invite transfer.Invite
	dir    string
	cfg    transfer.Config
	h      transfer.Handler
	end    chan error
	result transfer.Result
}

func start(t *testing.T, options ...nsgotest.Option) (*nsgotest.App, chan *call) {
	t.Helper()
	calls := make(chan *call, 4)
	run := func(c *call) (transfer.Result, error) {
		c.end = make(chan error, 1)
		calls <- c
		select {
		case err := <-c.end:
			return c.result, err
		case <-c.ctx.Done():
			return transfer.Result{}, &transfer.Error{Reason: transfer.ReasonCancelled, Err: c.ctx.Err()}
		}
	}
	b := backend{
		send: func(ctx context.Context, paths []string, text string, cfg transfer.Config, h transfer.Handler) (transfer.Result, error) {
			return run(&call{ctx: ctx, paths: paths, text: text, cfg: cfg, h: h})
		},
		receive: func(ctx context.Context, in transfer.Invite, dir string, cfg transfer.Config, h transfer.Handler) (transfer.Result, error) {
			return run(&call{ctx: ctx, invite: in, dir: dir, cfg: cfg, h: h})
		},
	}
	options = append([]nsgotest.Option{nsgotest.Size(480, 680), nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Storage(map[string]string{"settings": `{"version":0,"value":{"nearbyDisabled":true}}`})}, options...)
	// lastApp lets a test do what a phone's picker cannot be told to.
	lastApp = nil
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		lastApp = newApp(cx, b)
		return lastApp.view(cx)
	}, options...)
	return app, calls
}

var lastApp *app

func next(t *testing.T, calls chan *call) *call {
	t.Helper()
	select {
	case c := <-calls:
		return c
	case <-time.After(wait):
		t.Fatal("no transfer started")
		return nil
	}
}

func fileURL(p string) string { return (&url.URL{Scheme: "file", Path: filepath.ToSlash(p)}).String() }

func TestSend(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "photo.jpg")
	if err := os.WriteFile(file, make([]byte, 1500), 0o644); err != nil {
		t.Fatal(err)
	}
	app, calls := start(t)
	if app.Enabled("id:send") {
		t.Error("there is nothing to send yet")
	}
	app.DropFiles("id:drop-zone", fileURL(file), fileURL(dir))
	app.WaitFor("id:items >> text:photo.jpg", wait)
	app.WaitFor("id:items >> text:1.5 KB", wait)
	app.WaitFor("id:items >> text:Folder", wait)
	app.Press("id:send")

	c := next(t, calls)
	if !slices.Equal(c.paths, []string{file, dir}) || c.text != "" || c.cfg.Hidden || c.cfg.LocalOnly || c.cfg.CacheDir == "" {
		t.Errorf("sending %q with %+v", c.paths, c.cfg)
	}
	in := transfer.Invite{Code: "apple-river-stone"}
	c.h.Invite(in)
	c.h.Stage(transfer.StageWaiting)
	app.WaitFor("id:invite", wait)
	app.WaitFor("id:qr", wait)
	app.Press("id:copy-code")
	if app.Clipboard != in.Code {
		t.Errorf("copied %q", app.Clipboard)
	}
	app.Press("id:copy-link")
	if app.Clipboard != in.String() {
		t.Errorf("copied %q", app.Clipboard)
	}
	c.h.Stage(transfer.StageConnected)
	app.WaitFor("text:Waiting for the other side to accept", wait)
	c.h.Stage(transfer.StageMoving)
	c.h.Progress(transfer.Progress{File: "photo.jpg", Done: 500, Total: 1000, Speed: 100})
	app.WaitFor("text:50%", wait)
	app.WaitFor("text:500 B of 1.0 KB · 100 B/s · 5 s left", wait)
	c.result = transfer.Result{Files: []transfer.File{{Name: "photo.jpg", Size: 1500}}, Total: 1500}
	c.end <- nil
	app.WaitFor("text:What a relief!", wait)
	app.WaitFor("text:Sent photo.jpg · 1.5 KB", wait)
	app.Press("id:done") // flushes first
	app.WaitFor("id:drop-zone", wait)

	app.Press("id:history")
	app.WaitFor("id:records >> text:photo.jpg · 1.5 KB", wait)
	app.Press("id:clear-history")
	app.WaitForGone("id:records", wait)
	app.Press("id:back")
	app.WaitFor("id:send", wait)
}

func TestSendText(t *testing.T) {
	app, calls := start(t)
	app.Press("id:kind-text")
	app.Type("id:message", "hello")
	app.Press("id:send")
	if c := next(t, calls); c.text != "hello" || len(c.paths) != 0 {
		t.Errorf("sending %q and %q", c.text, c.paths)
	}
}

func TestReceive(t *testing.T) {
	app, calls := start(t)
	app.Press("id:tab-receive")
	app.Type("id:code", "hello")
	app.Press("id:receive")
	app.WaitFor("id:code-error", wait)
	app.Clear("id:code")
	app.Type("id:code", "apple river stone")
	app.Press("id:receive")

	c := next(t, calls)
	if c.invite.Code != "apple-river-stone" || !filepath.IsAbs(c.dir) {
		t.Errorf("receiving %+v into %q", c.invite, c.dir)
	}
	c.h.Stage(transfer.StageWaiting)
	app.WaitFor("text:Looking for the sender", wait)
	answers := make(chan bool, 2)
	go func() {
		answers <- c.h.Verify(c.ctx, [2]string{"velvet", "harbor"})
		answers <- c.h.Offer(c.ctx, transfer.Offer{Files: []transfer.File{{Name: "a/b.txt", Size: 12}, {Name: "c.txt", Size: 8}}, Total: 20})
	}()
	app.WaitFor("text:velvet harbor", wait)
	app.Press("id:words-match")
	app.WaitFor("id:offer >> text:a/b.txt", wait)
	app.Press("id:accept")
	if a, b := <-answers, <-answers; !a || !b {
		t.Errorf("answers: %v, %v", a, b)
	}
	c.result = transfer.Result{Files: []transfer.File{{Name: "a/b.txt", Size: 12}, {Name: "c.txt", Size: 8}}, Total: 20, Path: "/tmp/a"}
	c.end <- nil
	app.WaitFor("text:Received 2 files · 20 B", wait)
	app.WaitFor("id:reveal", wait)
}

func TestReceiveText(t *testing.T) {
	app, calls := start(t)
	app.Press("id:tab-receive")
	app.Type("id:code", "apple-river-stone")
	app.Submit("id:code")
	c := next(t, calls)
	c.result = transfer.Result{Files: []transfer.File{{Name: "croc-stdin-1", Size: 20}}, Total: 20, Text: "https://example.com\n"}
	c.end <- nil
	app.WaitFor("id:text", wait)
	app.WaitFor("id:open-link", wait)
	app.Press("id:copy-text")
	if app.Clipboard != c.result.Text {
		t.Errorf("copied %q", app.Clipboard)
	}
	app.Press("id:history")
	app.WaitFor("id:records >> text:a message · 20 B", wait)
	if app.Exists("text:example.com") {
		t.Error("the history shows the message")
	}
}

func TestDecline(t *testing.T) {
	app, calls := start(t)
	app.Press("id:tab-receive")
	app.Type("id:code", "apple-river-stone")
	app.Press("id:receive")
	c := next(t, calls)
	answer := make(chan bool, 1)
	go func() { answer <- c.h.Offer(c.ctx, transfer.Offer{Text: true, Total: 5}) }()
	app.WaitFor("id:decline", wait)
	app.Press("id:decline")
	if <-answer {
		t.Error("declining accepted")
	}
	c.end <- &transfer.Error{Reason: transfer.ReasonDeclined, Err: errors.New("refused files")}
	app.WaitFor("id:code", wait)
	app.Settle()
	if app.Exists("id:error") {
		t.Error("declining shows an error")
	}
}

func TestCancel(t *testing.T) {
	app, calls := start(t)
	app.Press("id:kind-text")
	app.Type("id:message", "hello")
	app.Press("id:send")
	c := next(t, calls)
	c.h.Invite(transfer.Invite{Code: "apple-river-stone"})
	app.WaitFor("id:invite", wait)
	app.Press("id:cancel")
	select {
	case <-c.ctx.Done():
	case <-time.After(wait):
		t.Fatal("the transfer goes on")
	}
	// What was to be sent is still there.
	app.WaitFor("id:message", wait)
	if text := app.Find("id:message").Text; text != "hello" {
		t.Errorf("the message is now %q", text)
	}
}

func TestFailure(t *testing.T) {
	app, calls := start(t, nsgotest.Storage(map[string]string{"settings": `{"version":0,"value":{"hidden":true,"proxy":"127.0.0.1:9150"}}`}))
	app.WaitFor("id:mode", wait)
	app.Press("id:kind-text")
	app.Type("id:message", "hello")
	app.Press("id:send")
	c := next(t, calls)
	if !c.cfg.Hidden || c.cfg.Proxy != "127.0.0.1:9150" {
		t.Errorf("sending with %+v", c.cfg)
	}
	c.end <- &transfer.Error{Reason: transfer.ReasonProxy, Err: errors.New("connection refused")}
	app.WaitFor("text:no proxy answers at 127.0.0.1:9150", wait)
	app.Press("id:retry")
	if c := next(t, calls); c.text != "hello" {
		t.Errorf("trying again sends %q", c.text)
	}
}

func TestSettings(t *testing.T) {
	app, calls := start(t)
	app.Press("id:settings")
	app.Press("id:hidden")
	app.WaitFor("id:proxy", wait)
	app.Press("id:local-only") // turns hidden mode off, as it needs the internet
	app.WaitForGone("id:proxy", wait)
	app.Press("id:verify")
	app.ScrollIntoView("id:relay")
	app.Type("id:relay", "https://")
	app.WaitFor("text:This address can't be used", wait)
	app.Clear("id:relay")
	app.Type("id:relay", "relay.example.com")
	app.Type("id:relay-password", "secret")
	app.Press("id:back")
	app.WaitFor("text:Only on this network", wait)
	app.Press("id:kind-text")
	app.Type("id:message", "hello")
	app.Press("id:send")
	c := next(t, calls)
	if cfg := c.cfg; cfg.Hidden || !cfg.LocalOnly || !cfg.Verify || cfg.Relay != "relay.example.com" || cfg.RelayPassword != "secret" {
		t.Errorf("sending with %+v", cfg)
	}
}

func TestFormatBytes(t *testing.T) {
	for n, want := range map[int64]string{0: "0 B", 999: "999 B", 1000: "1.0 KB", 999_960: "1.0 MB", 1_500_000_000: "1.5 GB"} {
		if got := formatBytes(n); got != want {
			t.Errorf("formatBytes(%d) = %q, want %q", n, got, want)
		}
	}
}
