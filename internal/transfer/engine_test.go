package transfer

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/schollz/croc/v11/src/codephrase"
	"github.com/schollz/croc/v11/src/tcp"
)

const (
	peerEnv       = "PEE2PEE_TEST_PEER"
	relayPassword = "test relay"
)

// job is one side of a transfer, run in a process of its own because the engine
// runs one transfer at a time.
type job struct {
	Config  Config
	Paths   []string
	Text    string
	Invite  *Invite // receives when set
	Dir     string
	Decline bool
	Differ  bool // says that the words differ
}

// event is a line a peer prints.
type event struct {
	Invite   *Invite    `json:",omitempty"`
	Stage    *Stage     `json:",omitempty"`
	Progress *Progress  `json:",omitempty"`
	Offer    *Offer     `json:",omitempty"`
	Words    *[2]string `json:",omitempty"`
	Result   *Result    `json:",omitempty"`
	Reason   Reason     `json:",omitempty"`
	Error    string     `json:",omitempty"`
}

func TestMain(m *testing.M) {
	if spec := os.Getenv(peerEnv); spec != "" {
		runPeer(spec)
		return
	}
	os.Exit(m.Run())
}

func runPeer(spec string) {
	var j job
	if err := json.Unmarshal([]byte(spec), &j); err != nil {
		panic(err)
	}
	events := make(chan event, 1024)
	printed := make(chan struct{})
	stdout := json.NewEncoder(os.Stdout)
	go func() {
		defer close(printed)
		for e := range events {
			_ = stdout.Encode(e)
		}
	}()
	// Closing the input cancels, as the user would.
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		cancel()
	}()
	h := Handler{
		Invite:   func(in Invite) { events <- event{Invite: &in} },
		Stage:    func(s Stage) { events <- event{Stage: &s} },
		Progress: func(p Progress) { events <- event{Progress: &p} },
		Offer: func(_ context.Context, o Offer) bool {
			events <- event{Offer: &o}
			return !j.Decline
		},
		Verify: func(_ context.Context, w [2]string) bool {
			events <- event{Words: &w}
			return !j.Differ
		},
	}
	var res Result
	var err error
	if j.Invite != nil {
		res, err = Receive(ctx, *j.Invite, j.Dir, j.Config, h)
	} else {
		res, err = Send(ctx, j.Paths, j.Text, j.Config, h)
	}
	if err != nil {
		events <- event{Reason: ReasonOf(err), Error: err.Error()}
	} else {
		events <- event{Result: &res}
	}
	close(events)
	<-printed
}

type peer struct {
	t      *testing.T
	name   string
	events chan event
	seen   []event
	cancel func()
}

func startPeer(t *testing.T, name string, j job) *peer {
	t.Helper()
	spec, err := json.Marshal(j)
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), peerEnv+"="+string(spec))
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	p := &peer{t: t, name: name, events: make(chan event, 4096), cancel: func() { in.Close() }}
	go func() {
		defer close(p.events)
		lines := bufio.NewScanner(out)
		lines.Buffer(nil, 4<<20)
		for lines.Scan() {
			var e event
			if json.Unmarshal(lines.Bytes(), &e) != nil {
				e = event{Error: "stray output: " + lines.Text()}
			}
			p.events <- e
		}
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	return p
}

// until returns the first event that ok accepts.
func (p *peer) until(ok func(event) bool) event {
	p.t.Helper()
	timeout := time.After(60 * time.Second)
	for {
		select {
		case e, open := <-p.events:
			if !open {
				p.t.Fatalf("%s ended early; it said %s", p.name, p.log())
			}
			p.seen = append(p.seen, e)
			if ok(e) {
				return e
			}
			if e.Result != nil || e.Error != "" {
				p.t.Fatalf("%s ended early; it said %s", p.name, p.log())
			}
		case <-timeout:
			p.t.Fatalf("%s hangs; it said %s", p.name, p.log())
		}
	}
}

func (p *peer) log() string {
	text, _ := json.Marshal(p.seen)
	return string(text)
}

func (p *peer) invite() *Invite {
	p.t.Helper()
	return p.until(func(e event) bool { return e.Invite != nil }).Invite
}

func (p *peer) result() Result {
	p.t.Helper()
	return *p.until(func(e event) bool { return e.Result != nil }).Result
}

func (p *peer) fails(want Reason) {
	p.t.Helper()
	e := p.until(func(e event) bool { return e.Error != "" })
	if e.Reason != want {
		p.t.Errorf("%s failed with %q (%s), want %q", p.name, e.Reason, e.Error, want)
	}
}

func (p *peer) words() *[2]string {
	for _, e := range p.seen {
		if e.Words != nil {
			return e.Words
		}
	}
	return nil
}

// startRelay runs a croc relay on this machine and returns its address.
func startRelay(t *testing.T) string {
	t.Helper()
	var ports []string
	for range 5 {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		ports = append(ports, strconv.Itoa(l.Addr().(*net.TCPAddr).Port))
		banner := ""
		if len(ports) == 5 {
			banner = strings.Join(ports[:4], ",")
		}
		go func() { _ = tcp.RunWithListener(l, relayPassword, tcp.WithBanner(banner), tcp.WithLogLevel("error")) }()
	}
	return net.JoinHostPort("127.0.0.1", ports[4])
}

func testConfig(t *testing.T, relay string) Config {
	return Config{Relay: relay, RelayPassword: relayPassword, CacheDir: t.TempDir()}
}

func write(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func wantFile(t *testing.T, path, content string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Error(err)
	} else if string(got) != content {
		t.Errorf("%s holds %d bytes that differ from the %d sent", path, len(got), len(content))
	}
}

func TestSendFiles(t *testing.T) {
	cfg := testConfig(t, startRelay(t))
	src, dst := t.TempDir(), t.TempDir()
	big := strings.Repeat("0123456789abcdef", 1<<20) // 16 MiB
	paths := []string{
		write(t, src, "big*.bin", big),
		write(t, src, "note.txt", "new"),
		filepath.Join(src, "folder"),
	}
	write(t, src, "bigger.bin", "matches the asterisk, but was not chosen")
	write(t, src, "folder/a/deep.txt", "deep")
	write(t, src, "folder/b.txt", "b")
	write(t, dst, "note.txt", "old")

	sender := startPeer(t, "sender", job{Config: cfg, Paths: paths})
	receiver := startPeer(t, "receiver", job{Config: cfg, Invite: sender.invite(), Dir: dst})
	offer := receiver.until(func(e event) bool { return e.Offer != nil }).Offer
	if len(offer.Files) != 4 || offer.Total != int64(len(big)+3+4+1) || offer.Text {
		t.Errorf("offer: %+v", offer)
	}
	if got := receiver.result(); got.Total != offer.Total || got.Text != "" {
		t.Errorf("received: %+v", got)
	}
	if got := sender.result(); got.Total != offer.Total || len(got.Files) != 4 {
		t.Errorf("sent: %+v", got)
	}
	wantFile(t, filepath.Join(dst, "big*.bin"), big)
	wantFile(t, filepath.Join(dst, "folder/a/deep.txt"), "deep")
	wantFile(t, filepath.Join(dst, "folder/b.txt"), "b")
	wantFile(t, filepath.Join(dst, "note.txt"), "old")
	entries, err := os.ReadDir(dst)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 4 { // the new note has a name of its own
		t.Errorf("the receive folder holds %v", entries)
	}
}

func TestSendSameNames(t *testing.T) {
	src := t.TempDir()
	paths := []string{write(t, src, "one/note.txt", "first"), write(t, src, "two/Note.txt", "second")}
	startPeer(t, "sender", job{Config: testConfig(t, startRelay(t)), Paths: paths}).fails(ReasonSameNames)
}

func TestSendText(t *testing.T) {
	cfg := testConfig(t, startRelay(t))
	const text = "merhaba dünya\nhttps://example.com/?a=1&b=%20\n"
	dst := t.TempDir()
	sender := startPeer(t, "sender", job{Config: cfg, Text: text})
	receiver := startPeer(t, "receiver", job{Config: cfg, Invite: sender.invite(), Dir: dst})
	if offer := receiver.until(func(e event) bool { return e.Offer != nil }).Offer; !offer.Text {
		t.Errorf("offer: %+v", offer)
	}
	if got := receiver.result(); got.Text != text {
		t.Errorf("received %q, want %q", got.Text, text)
	}
	sender.result()
	if entries, _ := os.ReadDir(dst); len(entries) != 0 {
		t.Errorf("the message left %v behind", entries)
	}
}

func TestDecline(t *testing.T) {
	cfg := testConfig(t, startRelay(t))
	sender := startPeer(t, "sender", job{Config: cfg, Text: "hi"})
	receiver := startPeer(t, "receiver", job{Config: cfg, Invite: sender.invite(), Dir: t.TempDir(), Decline: true})
	receiver.fails(ReasonDeclined)
	sender.fails(ReasonDeclined)
}

func TestVerify(t *testing.T) {
	cfg := testConfig(t, startRelay(t))
	cfg.Verify = true
	sender := startPeer(t, "sender", job{Config: cfg, Text: "hi"})
	receiver := startPeer(t, "receiver", job{Config: cfg, Invite: sender.invite(), Dir: t.TempDir()})
	receiver.result()
	sender.result()
	a, b := sender.words(), receiver.words()
	if a == nil || b == nil || *a != *b || a[0] == "" {
		t.Errorf("words: %v and %v", a, b)
	}

	sender = startPeer(t, "sender", job{Config: cfg, Text: "hi"})
	receiver = startPeer(t, "receiver", job{Config: cfg, Invite: sender.invite(), Dir: t.TempDir(), Differ: true})
	receiver.fails(ReasonNotVerified)
	sender.fails(ReasonNotVerified)
}

func TestWrongCode(t *testing.T) {
	cfg := testConfig(t, startRelay(t))
	sender := startPeer(t, "sender", job{Config: cfg, Text: "hi"})
	in := *sender.invite()
	other, err := codephrase.Generate()
	if err != nil {
		t.Fatal(err)
	}
	// The first word finds the sender, the others prove the code.
	room, _, _ := strings.Cut(in.Code, "-")
	_, secret, _ := strings.Cut(other, "-")
	receive := func(code string) *peer {
		return startPeer(t, "receiver", job{Config: cfg, Invite: &Invite{Code: code, Relay: in.Relay}, Dir: t.TempDir()})
	}
	receive("zoo-" + secret).fails(ReasonNotReady)
	receive(room + "-" + secret).fails(ReasonWrongCode)
	sender.fails(ReasonWrongCode)
}

func TestCancel(t *testing.T) {
	cfg := testConfig(t, startRelay(t))
	sender := startPeer(t, "sender", job{Config: cfg, Text: "hi"})
	sender.invite()
	time.Sleep(300 * time.Millisecond)
	sender.cancel()
	sender.fails(ReasonCancelled)
}

func TestRelayDown(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
	cfg := testConfig(t, l.Addr().String())
	code, err := codephrase.Generate()
	if err != nil {
		t.Fatal(err)
	}
	startPeer(t, "receiver", job{Config: cfg, Invite: &Invite{Code: code}, Dir: t.TempDir()}).fails(ReasonRelay)
}

// proxy is a SOCKS5 server that connects every name to one address.
type proxy struct {
	address string
	target  func(port string) string
	moved   atomic.Int64
}

func startProxy(t *testing.T) *proxy {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	p := &proxy{address: l.Addr().String()}
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go p.serve(conn)
		}
	}()
	return p
}

func (p *proxy) serve(conn net.Conn) {
	defer conn.Close()
	buf := make([]byte, 262)
	if _, err := io.ReadFull(conn, buf[:2]); err != nil {
		return
	}
	if _, err := io.ReadFull(conn, buf[:buf[1]]); err != nil {
		return
	}
	if _, err := conn.Write([]byte{5, 0}); err != nil {
		return
	}
	if _, err := io.ReadFull(conn, buf[:5]); err != nil || buf[3] != 3 { // names only
		return
	}
	n := int(buf[4]) + 2
	if _, err := io.ReadFull(conn, buf[:n]); err != nil {
		return
	}
	port := binary.BigEndian.Uint16(buf[n-2:])
	out, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(int(port))))
	if err != nil {
		_, _ = conn.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	defer out.Close()
	if _, err := conn.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0}); err != nil {
		return
	}
	go func() {
		n, _ := io.Copy(out, conn)
		p.moved.Add(n)
		out.(*net.TCPConn).CloseWrite()
	}()
	n64, _ := io.Copy(conn, out)
	p.moved.Add(n64)
}

// TestHidden sends more than croc's threshold for direct UDP connections, and
// checks that all of it still went through each side's proxy.
func TestHidden(t *testing.T) {
	_, port, _ := net.SplitHostPort(startRelay(t))
	const size = 130 << 20
	src := filepath.Join(t.TempDir(), "large.bin")
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	random := make([]byte, 1<<20)
	for i := range random {
		random[i] = byte(i * i >> 7)
	}
	for i := range size >> 20 {
		random[0] = byte(i)
		if _, err := f.Write(random); err != nil {
			t.Fatal(err)
		}
	}
	f.Close()

	a, b := startProxy(t), startProxy(t)
	cfg := testConfig(t, "relay.example.com:"+port)
	cfg.Hidden = true
	cfg.Proxy = a.address
	sender := startPeer(t, "sender", job{Config: cfg, Paths: []string{src}})
	cfg.Proxy = b.address
	receiver := startPeer(t, "receiver", job{Config: cfg, Invite: sender.invite(), Dir: t.TempDir()})
	receiver.result()
	sender.result()
	deadline := time.Now().Add(5 * time.Second)
	for (a.moved.Load() < size || b.moved.Load() < size) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if a.moved.Load() < size || b.moved.Load() < size {
		t.Errorf("only %d and %d of %d bytes went through the proxies", a.moved.Load(), b.moved.Load(), size)
	}
}

func TestHiddenFailsClosed(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
	cfg := testConfig(t, "relay.example.com:9009")
	cfg.Hidden = true
	cfg.Proxy = l.Addr().String()
	startPeer(t, "sender", job{Config: cfg, Text: "hi"}).fails(ReasonProxy)
	cfg.Relay = "192.168.1.2:9009"
	startPeer(t, "sender", job{Config: cfg, Text: "hi"}).fails(ReasonHiddenRelay)
}

// TestLocalOnly has no sender to find: croc's discovery ignores the machine it
// runs on, so a transfer needs two.
func TestLocalOnly(t *testing.T) {
	cfg := Config{LocalOnly: true, CacheDir: t.TempDir()}
	code, err := codephrase.Generate()
	if err != nil {
		t.Fatal(err)
	}
	receiver := startPeer(t, "receiver", job{Config: cfg, Invite: &Invite{Code: code}, Dir: t.TempDir()})
	receiver.until(func(e event) bool { return e.Stage != nil && *e.Stage == StageWaiting })
	time.Sleep(time.Second)
	receiver.cancel()
	receiver.fails(ReasonCancelled)
}
