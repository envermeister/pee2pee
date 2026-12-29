// Package transfer sends and receives files with croc, inside the app's own
// process. It knows nothing of the user interface.
package transfer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/schollz/croc/v11/src/codephrase"
	"github.com/schollz/croc/v11/src/comm"
	"github.com/schollz/croc/v11/src/croc"
	"github.com/schollz/croc/v11/src/logger"
	"github.com/schollz/croc/v11/src/models"
	"github.com/schollz/croc/v11/src/pakekey"
	"github.com/schollz/croc/v11/src/publicrelay"
	"github.com/schollz/croc/v11/src/tcp"
)

// DefaultProxy is where the Tor service listens.
const DefaultProxy = "127.0.0.1:9050"

// The croc CLI's own defaults, which both sides must share.
const (
	multicastAddress = "239.255.255.250"
	hashAlgorithm    = "xxhash"
	localPort        = 9009
	localPorts       = 5
)

// Config is how a transfer connects.
type Config struct {
	// Relay is the user's own relay, empty for croc's public ones.
	Relay         string
	RelayPassword string
	// Hidden sends all traffic through the SOCKS5 proxy at Proxy, so neither
	// the relay nor the other side learns this device's address.
	Hidden bool
	Proxy  string
	// LocalOnly never leaves the local network.
	LocalOnly bool
	// Verify has both people compare two words before anything is sent.
	Verify bool
	// CacheDir is where the app may write files of its own.
	CacheDir string
}

// File is one file of a transfer, Name including its folder.
type File struct {
	Name string
	Size int64
	// ID identifies it to a transport that offers selective receives.
	ID string
}

// OfferSelection is the set a receiver checked in the offer dialog. It is
// mutable so the dialog can update it before answering.
type OfferSelection struct {
	Selected map[string]bool
}

func (s *OfferSelection) IDs(files []File) []string {
	if s == nil {
		return nil
	}
	var ids []string
	for _, f := range files {
		if s.Selected[f.ID] {
			ids = append(ids, f.ID)
		}
	}
	return ids
}

func (s *OfferSelection) Count() int {
	if s == nil {
		return 0
	}
	n := 0
	for _, on := range s.Selected {
		if on {
			n++
		}
	}
	return n
}

// Offer is what a sender wants to send.
type Offer struct {
	Files []File
	Total int64
	Text  bool
	// Peer is the sender's name when the transport knows it, as LocalSend does.
	Peer string
	// Selection is non-nil when the receiver may accept only some files.
	Selection *OfferSelection
}

// Stage is how far a transfer has come.
type Stage int

const (
	StageConnecting Stage = iota
	StageWaiting          // for the other side
	StageConnected
	StageMoving
)

// Progress is how much of a transfer is done.
type Progress struct {
	File  string
	Done  int64
	Total int64
	// Speed is in bytes a second.
	Speed float64
}

// Handler hears about a transfer, on the transfer's goroutines. Offer and
// Verify wait for the user and must return when ctx ends.
type Handler struct {
	Invite   func(Invite)
	Stage    func(Stage)
	Progress func(Progress)
	Offer    func(ctx context.Context, offer Offer) bool
	Verify   func(ctx context.Context, words [2]string) bool
	// PIN asks for a receiver's PIN. wrong says the last one was refused.
	// It is only used by transports that have one, such as LocalSend.
	PIN func(ctx context.Context, peer string, wrong bool) (string, bool)
}

// Result is a finished transfer.
type Result struct {
	Files []File
	Total int64
	// Text is the message, when one was received.
	Text string
	// Path is what was received, or the folder holding it.
	Path string
}

// engine lets one transfer run at a time: croc keeps its proxy in a global and
// prints received text to the process's standard output.
var engine = make(chan struct{}, 1)

// localSearch is how long a receiver looks for its sender on the local network.
var localSearch = 20 * time.Second

// croc logs codes and addresses, to the standard output that text is read from.
func init() { logger.SetOutput(io.Discard) }

type run struct {
	cfg       Config
	h         Handler
	workDir   string
	client    *croc.Client
	secured   atomic.Bool
	files     atomic.Pointer[[]croc.FileInfo]
	accepted  *Offer
	endText   func() string
	cleanups  []func()
	waitWatch sync.WaitGroup
}

// Send sends paths, or text when it is not empty, and returns when the other
// side has them.
func Send(ctx context.Context, paths []string, text string, cfg Config, h Handler) (Result, error) {
	r, err := start(ctx, cfg, h)
	if err != nil {
		return Result{}, err
	}
	defer r.close()
	res, err := r.send(ctx, paths, text)
	return res, wrap(ctx, err, r.secured.Load())
}

// Receive receives into dir what the sender of in offers.
func Receive(ctx context.Context, in Invite, dir string, cfg Config, h Handler) (Result, error) {
	if in.Relay != "" {
		cfg.Relay = in.Relay
	}
	r, err := start(ctx, cfg, h)
	if err != nil {
		return Result{}, err
	}
	defer r.close()
	res, err := r.receive(ctx, in.Code, dir)
	return res, wrap(ctx, err, r.secured.Load())
}

// start waits for the engine and prepares the process for croc.
func start(ctx context.Context, cfg Config, h Handler) (_ *run, err error) {
	if cfg.Relay, err = NormalizeRelay(cfg.Relay); err != nil {
		return nil, err
	}
	if cfg.Hidden {
		if cfg.LocalOnly {
			return nil, errors.New("hidden mode cannot be used on the local network only")
		}
		if cfg.Relay != "" && exposesAddress(cfg.Relay) {
			return nil, &Error{ReasonHiddenRelay, fmt.Errorf("relay %s would reveal this device's address", cfg.Relay)}
		}
		if cfg.Proxy == "" {
			cfg.Proxy = DefaultProxy
		}
	}
	select {
	case engine <- struct{}{}:
	case <-ctx.Done():
		return nil, &Error{ReasonCancelled, ctx.Err()}
	}
	r := &run{cfg: cfg, h: h}
	r.cleanups = append(r.cleanups, func() { <-engine })
	defer func() {
		if err != nil {
			r.close()
		}
	}()

	r.stage(StageConnecting)
	comm.HttpProxy, comm.Socks5Proxy = "", ""
	if cfg.Hidden {
		if err := checkProxy(ctx, cfg.Proxy); err != nil {
			return nil, wrap(ctx, &Error{ReasonProxy, err}, false)
		}
		comm.Socks5Proxy = cfg.Proxy
		r.cleanups = append(r.cleanups, func() { comm.Socks5Proxy = "" })
	}

	// croc writes temporary files to the working directory, which is the
	// read-only root for an app opened from the Finder.
	if cfg.CacheDir != "" {
		if err := os.MkdirAll(cfg.CacheDir, 0o700); err != nil {
			return nil, err
		}
	}
	if r.workDir, err = os.MkdirTemp(cfg.CacheDir, "transfer-"); err != nil {
		return nil, err
	}
	r.cleanups = append(r.cleanups, func() { os.RemoveAll(r.workDir) })
	// croc spools small files to the system's temporary folder, which is
	// closed to Android's apps.
	if runtime.GOOS == "android" {
		os.Setenv("TMPDIR", r.workDir)
	}
	previous, wdErr := os.Getwd()
	if err := os.Chdir(r.workDir); err != nil {
		return nil, err
	}
	if wdErr == nil {
		r.cleanups = append(r.cleanups, func() { _ = os.Chdir(previous) })
	}

	// croc prints the code and its progress here, and the code is a secret.
	if null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0); err == nil {
		stderr := os.Stderr
		os.Stderr = null
		r.cleanups = append(r.cleanups, func() { os.Stderr = stderr; null.Close() })
	}
	return r, nil
}

func (r *run) close() {
	for _, f := range slices.Backward(r.cleanups) {
		f()
	}
	r.cleanups = nil
}

// checkProxy fails early, and with a clear reason, when nothing listens there.
func checkProxy(ctx context.Context, address string) error {
	dialer := net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return err
	}
	return conn.Close()
}

func (r *run) stage(s Stage) {
	if r.h.Stage != nil {
		r.h.Stage(s)
	}
}

func (r *run) send(ctx context.Context, paths []string, text string) (Result, error) {
	if text != "" {
		// The name is how croc knows that a file is a message.
		name := filepath.Join(r.workDir, "croc-stdin-message")
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			return Result{}, err
		}
		paths = []string{name}
	}
	literal := make([]string, len(paths))
	names := map[string]bool{}
	for i, p := range paths {
		if !filepath.IsAbs(p) {
			return Result{}, fmt.Errorf("%s is not an absolute path", p)
		}
		// The receiver's croc refuses these, once it is connected.
		name := strings.ToLower(filepath.Base(p))
		if names[name] {
			return Result{}, &Error{ReasonSameNames, fmt.Errorf("two items are named %s", filepath.Base(p))}
		}
		names[name] = true
		literal[i] = escapeGlob(p)
	}
	files, folders, folderCount, err := croc.GetFilesInfoContext(ctx, literal, false, false, nil)
	if err != nil {
		return Result{}, err
	}
	if len(files)+len(folders) == 0 {
		return Result{}, errors.New("there is nothing to send")
	}

	o, err := r.options(ctx, "", true)
	if err != nil {
		return Result{}, err
	}
	o.SendingText = text != ""
	if r.client, err = croc.NewCtx(ctx, o); err != nil {
		return Result{}, err
	}
	r.files.Store(&files)
	if r.h.Invite != nil {
		r.h.Invite(Invite{Code: o.SharedSecret, Relay: r.cfg.Relay})
	}
	r.stage(StageWaiting)
	if err := r.watch(func() error { return r.client.Send(files, folders, folderCount) }); err != nil {
		return Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	offer := offerOf(files, text != "")
	return Result{Files: offer.Files, Total: offer.Total}, nil
}

func (r *run) receive(ctx context.Context, code, dir string) (Result, error) {
	if !filepath.IsAbs(dir) {
		return Result{}, fmt.Errorf("%s is not an absolute path", dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Result{}, err
	}
	o, err := r.options(ctx, code, false)
	if err != nil {
		return Result{}, err
	}
	o.OutDir = dir
	o.Rename = true // keep files that are already there
	r.stage(StageWaiting)
	// croc looks for a sender on the local network for a fifth of a second.
	deadline := time.Now().Add(localSearch)
	for {
		if r.client, err = croc.NewCtx(ctx, o); err != nil {
			return Result{}, err
		}
		if r.cfg.Hidden {
			// Only a sender may choose the transport in croc's options, yet a
			// receiver that can use croc's direct UDP connections offers to,
			// and those go around the proxy. croc reads this field when it
			// connects.
			r.client.Options.Transport = croc.TransportRelay
		}
		err = r.watch(r.client.Receive)
		if !r.cfg.LocalOnly || ctx.Err() != nil || !isNoLocalSender(err) || time.Now().After(deadline) {
			break
		}
	}
	var text string
	if r.endText != nil {
		text = r.endText()
	}
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return Result{}, err
	}
	if r.accepted == nil {
		return Result{}, errors.New("the sender ended the transfer without offering anything")
	}
	res := Result{Files: r.accepted.Files, Total: r.accepted.Total, Text: text, Path: dir}
	if got := r.client.FilesToTransfer; len(got) > 0 && text == "" {
		// The first folder of what arrived, or the file itself.
		name := path.Join(filepath.ToSlash(got[0].FolderRemote), got[0].Name)
		top, _, _ := strings.Cut(name, "/")
		if p := filepath.Join(dir, top); exists(p) {
			res.Path = p
		}
	}
	return res, nil
}

// options are croc's for one side of a transfer. An empty code makes one.
func (r *run) options(ctx context.Context, code string, sender bool) (croc.Options, error) {
	ports := make([]string, localPorts)
	for i := range ports {
		ports[i] = strconv.Itoa(localPort + i)
	}
	o := croc.Options{
		IsSender:         sender,
		RelayPorts:       ports,
		RelayPassword:    models.DEFAULT_PASSPHRASE,
		Curve:            pakekey.DefaultCurve,
		HashAlgorithm:    hashAlgorithm,
		MulticastAddress: multicastAddress,
		OnlyLocal:        r.cfg.LocalOnly,
		DisableLocal:     r.cfg.Hidden,
		Confirm:          r.cfg.Verify,
		DisableClipboard: true,
		IgnoreStdin:      true,
		NoUpdateCheck:    true,
		Prompt:           r.prompt,
		VerifySAS:        r.verify,
	}
	if sender {
		o.NoPrompt = true
		if r.cfg.Hidden {
			o.Transport = croc.TransportRelay
		}
	}

	var err error
	if r.cfg.LocalOnly || r.cfg.Relay != "" {
		if code == "" {
			if code, err = codephrase.Generate(); err != nil {
				return o, err
			}
		}
		o.SharedSecret = code
		o.RelayAddress = r.cfg.Relay
		if r.cfg.RelayPassword != "" && !r.cfg.LocalOnly {
			o.RelayPassword = r.cfg.RelayPassword
		}
		return o, nil
	}

	// A public code also names its relay: its hash picks one from the list
	// that both sides look up.
	resolver := publicrelay.Resolver{CacheFile: filepath.Join(r.cfg.CacheDir, "relays.json")}
	directory, err := resolver.Resolve(ctx)
	if err != nil {
		return o, err
	}
	var index int
	if code == "" {
		timeout := publicrelay.ProbeTimeout
		if r.cfg.Hidden {
			timeout = 20 * time.Second // building a Tor circuit takes a while
		}
		if index, _, err = publicrelay.SelectFirst(ctx, directory.Addresses, timeout, tcp.MeasureServerLatencyContext); err != nil {
			return o, err
		}
		if code, err = codephrase.GenerateForRelay(index, len(directory.Addresses)); err != nil {
			return o, err
		}
	} else {
		if index, err = codephrase.RelayIndex(code, len(directory.Addresses)); err != nil {
			return o, err
		}
		o.RelayCandidates = directory.Candidates(code)
	}
	o.SharedSecret = code
	o.RelayAddress = directory.Addresses[index]
	o.PublicRelay = true
	return o, nil
}

// prompt answers croc's questions.
func (r *run) prompt(ctx context.Context, q croc.Question) (bool, error) {
	r.secured.Store(true)
	switch q.Kind {
	case croc.QuestionSend:
		return true, nil
	case croc.QuestionAccept:
		// croc runs this on the goroutine that sets SendingText.
		text := r.client.Options.SendingText
		offer := offerOf(q.Files, text)
		// After a lost connection croc asks again, for what is left of the
		// same offer.
		if r.accepted == nil || !sameFiles(r.accepted.Files, offer.Files) {
			if r.h.Offer == nil || !r.h.Offer(ctx, offer) {
				return false, ctx.Err()
			}
			r.accepted = &offer
		}
		files := slices.Clone(q.Files)
		r.files.Store(&files)
		if text && r.endText == nil {
			if err := r.captureText(); err != nil {
				return false, err
			}
		}
		return true, nil
	default:
		// Files never ask, since they are renamed. This is an empty folder
		// that already exists here with something in it.
		return false, nil
	}
}

func (r *run) verify(ctx context.Context, c croc.SASChallenge) (bool, error) {
	r.secured.Store(true)
	if r.h.Verify == nil {
		return false, nil
	}
	return r.h.Verify(ctx, c.Words), ctx.Err()
}

// captureText collects what croc prints: a received message has no other way
// out of it.
func (r *run) captureText() error {
	in, out, err := os.Pipe()
	if err != nil {
		return err
	}
	stdout := os.Stdout
	os.Stdout = out
	var text bytes.Buffer
	copied := make(chan struct{})
	go func() {
		defer close(copied)
		_, _ = io.Copy(&text, in)
	}()
	r.endText = sync.OnceValue(func() string {
		os.Stdout = stdout
		out.Close()
		<-copied
		in.Close()
		return text.String()
	})
	r.cleanups = append(r.cleanups, func() { r.endText() })
	return nil
}

// watch runs one side of a transfer and reports its progress.
func (r *run) watch(transfer func() error) error {
	done := make(chan struct{})
	r.waitWatch.Go(func() { r.poll(done) })
	err := transfer()
	close(done)
	r.waitWatch.Wait()
	if r.client.Step1ChannelSecured {
		r.secured.Store(true)
	}
	return err
}

const pollInterval = 150 * time.Millisecond

// poll reads croc's progress from its client, as croc has no callback for it.
// The fields are plain words that croc's goroutines write meanwhile, so a
// reading can be a moment old, but never torn on the 64-bit targets pee2pee
// builds for. The file list comes from r.files, not from the client.
func (r *run) poll(done <-chan struct{}) {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	stage := StageWaiting
	var m meter
	for {
		select {
		case <-done:
			return
		case now := <-ticker.C:
			if stage < StageConnected && r.client.Step1ChannelSecured {
				stage = StageConnected
				r.secured.Store(true)
				r.stage(stage)
			}
			files := r.files.Load()
			if files == nil {
				continue
			}
			sent := r.client.TotalSent
			if stage < StageMoving && sent > 0 {
				stage = StageMoving
				r.stage(stage)
			}
			if stage == StageMoving && r.h.Progress != nil {
				r.h.Progress(m.read(*files, r.client.FilesToTransferCurrentNum, sent, now))
			}
		}
	}
}

// meter turns croc's counters into Progress.
type meter struct {
	at    time.Time
	done  int64
	speed float64
}

// read has sent bytes of the file at current. croc sends small files in bundles
// without moving current, and counts their bytes as if that file went on, so
// the sum holds for them too.
func (m *meter) read(files []croc.FileInfo, current int, sent int64, now time.Time) Progress {
	var p Progress
	var before int64
	for i, f := range files {
		if i < current {
			before += f.Size
		}
		p.Total += f.Size
	}
	p.Done = min(before+sent, p.Total)
	var end int64
	for _, f := range files {
		end += f.Size
		if p.File = f.Name; p.Done < end {
			break
		}
	}
	if !m.at.IsZero() {
		if elapsed := now.Sub(m.at).Seconds(); elapsed > 0 {
			latest := float64(max(p.Done-m.done, 0)) / elapsed
			if m.speed == 0 {
				m.speed = latest
			} else {
				m.speed += 0.15 * (latest - m.speed)
			}
		}
	}
	m.at, m.done = now, p.Done
	p.Speed = m.speed
	return p
}

func offerOf(files []croc.FileInfo, text bool) Offer {
	offer := Offer{Text: text}
	for _, f := range files {
		name := path.Join(filepath.ToSlash(f.FolderRemote), f.Name)
		offer.Files = append(offer.Files, File{Name: name, Size: f.Size})
		offer.Total += f.Size
	}
	return offer
}

func sameFiles(a, b []File) bool {
	return slices.Equal(a, b)
}

var globEscaper = strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`)

// escapeGlob keeps croc from sending more than p, as it expands an asterisk in
// a file's name.
func escapeGlob(p string) string {
	if !strings.Contains(p, "*") {
		return p
	}
	return globEscaper.Replace(p)
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}
