package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/envermeister/pee2pee/internal/transfer"
)

// TestPhone runs on a phone target, where files are copies and the receive
// folder is fixed: nsgo test -target android -run TestPhone .
func TestPhone(t *testing.T) {
	target := nsgotest.Target()
	if target != "android" && !strings.HasPrefix(target, "ios") {
		t.Skip("a phone target")
	}
	app, calls := start(t, nsgotest.Idiom(core.IdiomPhone), nsgotest.Size(400, 800))
	if !app.Exists("id:pick-photos") {
		t.Error("no photo picker")
	}
	if app.Exists("id:receive-dir") {
		t.Error("the receive folder cannot change on a phone")
	}
	app.Press("id:settings")
	if app.Exists("id:local-only") {
		t.Error("local discovery is not offered on a phone")
	}
	if app.Exists("id:settings-receive-dir") {
		t.Error("the receive folder cannot change in settings either")
	}
	app.Back()
	app.WaitFor("id:pick-photos", wait)

	dir := t.TempDir()
	file := filepath.Join(dir, "photo.jpg")
	if err := os.WriteFile(file, make([]byte, 1500), 0o600); err != nil {
		t.Fatal(err)
	}
	app.PickFiles = func(nsgotest.FilePick) []core.File {
		return []core.File{{Path: file, Name: "photo.jpg", Size: 1500, Temporary: true}}
	}
	app.Press("id:pick-files")
	app.WaitFor("id:items", wait)
	app.Press("id:send")
	c := next(t, calls)
	if c.dir != "" {
		t.Error("sending has no receive folder")
	}
	c.h.Invite(transfer.Invite{Code: "apple-river-stone"})
	app.WaitFor("id:invite", wait)
	c.h.Stage(transfer.StageMoving)
	c.h.Progress(transfer.Progress{File: "photo.jpg", Done: 1500, Total: 1500})
	c.result = transfer.Result{Files: []transfer.File{{Name: "photo.jpg", Size: 1500}}, Total: 1500}
	c.end <- nil
	app.WaitFor("id:done", wait)
	app.Advance(time.Second)
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Error("the copy the phone made was not deleted")
	}
	app.Back() // leaves the outcome
	app.WaitFor("id:drop-zone", wait)
	app.Back() // and then the app itself
	if app.BackUnhandled == 0 {
		t.Error("back at the home page was swallowed")
	}
}

func TestPhoneFolderCopy(t *testing.T) {
	if nsgotest.Target() != "android" {
		t.Skip("only Android's folders have no path")
	}
	app, calls := start(t, nsgotest.Idiom(core.IdiomPhone), nsgotest.Size(400, 800))
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "a.txt"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory {
		return []core.Directory{{Name: "trip", FS: os.DirFS(dir)}}
	}
	app.Press("id:pick-folder")
	app.WaitFor("id:items", wait)
	app.Press("id:send")
	c := next(t, calls)
	if len(c.paths) != 1 || !filepath.IsAbs(c.paths[0]) {
		t.Fatalf("copied to %q", c.paths)
	}
	data, err := os.ReadFile(filepath.Join(c.paths[0], "sub", "a.txt"))
	if err != nil || string(data) != "hello" {
		t.Fatalf("copied folder: %q, %v", data, err)
	}
	c.end <- nil
	c.result = transfer.Result{}
	app.WaitFor("id:done", wait)
	app.Advance(time.Second)
	if _, err := os.Stat(c.paths[0]); !os.IsNotExist(err) {
		t.Error("the folder copy was not deleted")
	}
}
