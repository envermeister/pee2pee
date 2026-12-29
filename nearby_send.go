package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/envermeister/pee2pee/internal/localsend"
	"github.com/envermeister/pee2pee/internal/transfer"
)

// localUpload is one file offered to a LocalSend peer.
type localUpload struct {
	dto  localsend.File
	open func() (io.ReadCloser, error)
	text string
}

// makeUploads flattens the chosen items, keeping each folder's name at the
// front of its files, as croc does.
func makeUploads(items []item, message string) ([]localUpload, error) {
	var out []localUpload
	for _, it := range items {
		if it.Folder {
			root := it.Name
			err := filepath.WalkDir(it.Path, func(name string, entry fs.DirEntry, err error) error {
				if err != nil || entry == nil {
					return nil
				}
				if entry.IsDir() {
					if name != it.Path && strings.HasPrefix(entry.Name(), ".") {
						return fs.SkipDir
					}
					return nil
				}
				if entry.Type()&fs.ModeSymlink != 0 || nearbySkipName(entry.Name()) {
					return nil
				}
				info, err := entry.Info()
				if err != nil || !info.Mode().IsRegular() {
					return nil
				}
				rel, err := filepath.Rel(it.Path, name)
				if err != nil {
					return nil
				}
				display := filepath.Join(root, rel)
				path := name
				out = append(out, localUpload{dto: localsend.File{ID: localsend.NewID(8), FileName: filepath.ToSlash(display),
					Size: info.Size(), FileType: localsend.MIMEForName(display),
					Metadata: &localsend.Metadata{Modified: info.ModTime().UTC().Format(time.RFC3339Nano)}},
					open: func() (io.ReadCloser, error) { return os.Open(path) }})
				return nil
			})
			if err != nil {
				return nil, err
			}
			continue
		}
		info, err := os.Stat(it.Path)
		if err != nil {
			return nil, err
		}
		path, name := it.Path, it.Name
		out = append(out, localUpload{dto: localsend.File{ID: localsend.NewID(8), FileName: name, Size: info.Size(),
			FileType: localsend.MIMEForName(name), Metadata: &localsend.Metadata{Modified: info.ModTime().UTC().Format(time.RFC3339Nano)}},
			open: func() (io.ReadCloser, error) { return os.Open(path) }})
	}
	if message != "" {
		content := []byte(message)
		out = append(out, localUpload{dto: localsend.File{ID: localsend.NewID(8), FileName: localsend.NewID(8) + ".txt",
			Size: int64(len(content)), FileType: "text/plain", Preview: message}, text: message,
			open: func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(content)), nil }})
	}
	if len(out) == 0 {
		return nil, errors.New("there is nothing to send")
	}
	return out, nil
}

func nearbySkipName(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch strings.ToLower(name) {
	case "thumbs.db", "desktop.ini":
		return true
	}
	return false
}

// send uploads items to target. It runs on the transfer goroutine and reports
// through the same handler croc uses.
func (s *nearbyService) send(ctx context.Context, target localsend.Device, items []item, message string, h transfer.Handler) (transfer.Result, error) {
	node := s.currentNode()
	if node == nil {
		return transfer.Result{}, &transfer.Error{Reason: transfer.ReasonNotReady, Err: errors.New("the nearby receiver is not running")}
	}
	uploads, err := makeUploads(items, message)
	if err != nil {
		return transfer.Result{}, err
	}
	offered := make([]localsend.File, len(uploads))
	for i, f := range uploads {
		offered[i] = f.dto
	}
	client, self := node.Client(), node.Self()
	var answer localsend.PrepareUploadResponse
	pin := ""
	for {
		answer, err = client.PrepareUpload(ctx, target, self, offered, pin)
		if !errors.Is(err, localsend.ErrPINRequired) {
			break
		}
		if h.PIN == nil {
			return transfer.Result{}, &transfer.Error{Reason: transfer.ReasonPassword, Err: err}
		}
		var ok bool
		pin, ok = h.PIN(ctx, target.Alias, pin != "")
		if !ok {
			return transfer.Result{}, &transfer.Error{Reason: transfer.ReasonCancelled, Err: context.Canceled}
		}
	}
	if err != nil {
		return transfer.Result{}, nearbyError(ctx, err)
	}
	if h.Stage != nil {
		h.Stage(transfer.StageMoving)
	}

	var total int64
	var accepted []transfer.File
	for _, f := range uploads {
		if _, ok := answer.Files[f.dto.ID]; ok {
			total += f.dto.Size
			accepted = append(accepted, transfer.File{Name: f.dto.FileName, Size: f.dto.Size})
		}
	}
	result := transfer.Result{Files: accepted, Total: total, Text: message}
	var done int64
	lastAt, lastDone := time.Time{}, int64(0)
	report := func(name string) {
		if h.Progress == nil {
			return
		}
		now := time.Now()
		speed := float64(0)
		if !lastAt.IsZero() && now.Sub(lastAt) > 0 {
			speed = float64(done-lastDone) / now.Sub(lastAt).Seconds()
		}
		lastAt, lastDone = now, done
		h.Progress(transfer.Progress{File: name, Done: done, Total: total, Speed: speed})
	}
	for _, f := range uploads {
		token, ok := answer.Files[f.dto.ID]
		if !ok {
			continue
		}
		if err := ctx.Err(); err != nil {
			s.cancelRemote(client, target, answer.SessionID)
			return transfer.Result{}, &transfer.Error{Reason: transfer.ReasonCancelled, Err: err}
		}
		content, err := f.open()
		if err != nil {
			s.cancelRemote(client, target, answer.SessionID)
			return transfer.Result{}, err
		}
		lastReport := time.Time{}
		base := done
		err = client.Upload(ctx, target, answer.SessionID, f.dto.ID, token, content, f.dto.Size, func(n int64) {
			done = base + n
			if n < f.dto.Size && time.Since(lastReport) < 140*time.Millisecond {
				return
			}
			lastReport = time.Now()
			report(f.dto.FileName)
		})
		if err != nil {
			s.cancelRemote(client, target, answer.SessionID)
			return transfer.Result{}, nearbyError(ctx, err)
		}
		done = base + f.dto.Size
		report(f.dto.FileName)
	}
	return result, nil
}

func (s *nearbyService) cancelRemote(client *localsend.Client, target localsend.Device, sessionID string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = client.Cancel(ctx, target, sessionID)
	}()
}

func nearbyError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil || errors.Is(err, context.Canceled) {
		return &transfer.Error{Reason: transfer.ReasonCancelled, Err: context.Canceled}
	}
	reason := transfer.ReasonOther
	switch {
	case errors.Is(err, localsend.ErrRejected), errors.Is(err, localsend.ErrNoFiles):
		reason = transfer.ReasonDeclined
	case errors.Is(err, localsend.ErrBusy):
		reason = transfer.ReasonBusy
	case errors.Is(err, localsend.ErrChecksum):
		reason = transfer.ReasonChecksum
	case errors.Is(err, localsend.ErrPINRequired):
		reason = transfer.ReasonPassword
	}
	return &transfer.Error{Reason: reason, Err: err}
}
