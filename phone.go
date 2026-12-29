package main

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/mobile"
)

// phone says whether this is a phone or a tablet. There the app has a storage
// of its own, gets copies of what is picked, and stops soon after it leaves the
// screen.
func (a *app) phone() bool {
	os := a.cx.Env().OS()
	return os == core.OSIOS || os == core.OSAndroid
}

// androidDownloads is the folder every app may add files to, from Android 11.
const androidDownloads = "/storage/emulated/0/Download"

// phoneReceiveDir is a folder that the phone's own file manager shows.
func (a *app) phoneReceiveDir() string {
	if a.cx.Env().OS() == core.OSAndroid {
		return filepath.Join(androidDownloads, "pee2pee")
	}
	// nsgo.yaml has the Files app show it, as On My iPhone › pee2pee.
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(a.cx.DataDir(), "Received")
	}
	return filepath.Join(home, "Documents")
}

// place names a folder or file as the user finds it.
func (a *app) place(p string) string {
	if !a.phone() {
		return shortPath(p)
	}
	rest, err := filepath.Rel(a.phoneReceiveDir(), p)
	if err != nil || strings.HasPrefix(rest, "..") {
		return p
	}
	name := "Files › pee2pee"
	if a.cx.Env().OS() == core.OSAndroid {
		name = "Downloads › pee2pee"
	}
	if rest == "." {
		return name
	}
	return name + " › " + strings.ReplaceAll(rest, string(filepath.Separator), " › ")
}

// canReveal says whether reveal works here. Android has no address for a folder.
func (a *app) canReveal() bool { return a.cx.Env().OS() != core.OSAndroid }

// filesURL opens p in the iPhone's Files app.
func filesURL(p string) string {
	return (&url.URL{Scheme: "shareddocuments", Path: p}).String()
}

// keepRunning lets a transfer go on when the user looks away.
func (a *app) keepRunning(cx *core.Scope) {
	cx.Effect(func() {
		if a.running.Get() {
			cx.KeepAwake("Transferring files", core.KeepAwakeOptions{Display: a.phone()})
		}
	})
	// iOS grants about half a minute.
	cx.Effect(func() {
		if a.running.Get() && cx.Env().Lifecycle() == core.LifecycleBackground {
			cx.HoldBackgroundTime("Transferring files", nil)
		}
	})
	// Android goes on for hours, and says so in a notification.
	cx.Effect(func() {
		if !a.running.Get() || cx.Env().OS() != core.OSAndroid {
			return
		}
		title := "Sending"
		if a.direction.GetUntracked() == receiving {
			title = "Receiving"
		}
		// Without it the transfer still runs while the app shows.
		if sync, err := mobile.StartDataSync(mobile.DataSyncOptions{WakeLock: true,
			Notification: mobile.DataSyncNotification{Title: title, Indeterminate: true}}); err == nil {
			cx.Cleanup(sync.Stop)
		}
	})
}

// goBack answers Android's back button and gesture.
func (a *app) goBack() bool {
	switch {
	case a.pin.GetUntracked() != nil:
		a.pin.GetUntracked().answer("", false)
	case a.page.GetUntracked() != pageHome:
		a.page.Set(pageHome)
	case a.outcome.GetUntracked() != nil:
		a.leave()
	default:
		return false
	}
	return true
}

func (a *app) pickPhotos() {
	a.cx.PickMedia(core.PickMediaOptions{Multiple: true}, func(files []core.File, err error) {
		if err != nil {
			a.toastError("The photos could not be opened", err)
			return
		}
		a.addFiles(files)
	})
}

// copyFolders copies folders that have no path, as Android's, where croc can
// read them.
func (a *app) copyFolders(dirs []core.Directory) {
	a.copying.Set(true)
	cache := a.cx.CacheDir()
	go func() {
		var paths []string
		var failed error
		for _, d := range dirs {
			p, err := copyFolder(cache, d)
			if err != nil {
				failed = err
				continue
			}
			paths = append(paths, p)
		}
		a.cx.Post(func() {
			a.copying.Set(false)
			a.add(paths, true)
			if failed != nil {
				a.toastError("The folder could not be read", failed)
			}
		})
	}()
}

func copyFolder(cache string, d core.Directory) (string, error) {
	if err := os.MkdirAll(cache, 0o700); err != nil {
		return "", err
	}
	parent, err := os.MkdirTemp(cache, "folder-")
	if err != nil {
		return "", err
	}
	name := filepath.Base(d.Name)
	if name == "." || name == ".." || name == string(filepath.Separator) {
		name = "Folder"
	}
	p := filepath.Join(parent, name)
	if err := os.CopyFS(p, d); err != nil {
		os.RemoveAll(parent)
		return "", err
	}
	return p, nil
}

// discard deletes the copies the phone made of items.
func discard(items []item) {
	for _, it := range items {
		if it.Temporary {
			os.RemoveAll(it.Path)
			os.Remove(filepath.Dir(it.Path)) // fails until its last one is gone
		}
	}
}

// discardOld deletes copies that an earlier run left behind.
func discardOld(cache string) {
	for _, pattern := range []string{"folder-*", "transfer-*"} {
		old, _ := filepath.Glob(filepath.Join(cache, pattern))
		for _, p := range old {
			if info, err := os.Stat(p); err == nil && time.Since(info.ModTime()) > time.Hour {
				os.RemoveAll(p)
			}
		}
	}
}
