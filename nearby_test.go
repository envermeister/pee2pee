package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"
	"golang.org/x/net/ipv4"

	"github.com/envermeister/pee2pee/internal/localsend"
)

// nearbyPeer is a small LocalSend receiver on the other end of the wire.
type nearbyPeer struct {
	server      *httptest.Server
	fingerprint string
	alias       string
	port        int
	pin         string

	mu      sync.Mutex
	files   map[string][]byte
	offered map[string]localsend.File
	prepare int
}

func newNearbyPeer(t *testing.T) *nearbyPeer {
	t.Helper()
	p := &nearbyPeer{fingerprint: strings.Repeat("AB", 32), alias: "Test Phone", files: map[string][]byte{}, offered: map[string]localsend.File{}}
	mux := http.NewServeMux()
	mux.HandleFunc(localsend.APIPrefix+"/register", func(w http.ResponseWriter, r *http.Request) {
		writeNearbyJSON(w, p.self())
	})
	mux.HandleFunc(localsend.APIPrefix+"/info", func(w http.ResponseWriter, r *http.Request) { writeNearbyJSON(w, p.self()) })
	mux.HandleFunc(localsend.APIPrefix+"/prepare-upload", func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		p.prepare++
		p.mu.Unlock()
		if p.pin != "" && r.URL.Query().Get("pin") != p.pin {
			http.Error(w, "PIN required", http.StatusUnauthorized)
			return
		}
		var body localsend.PrepareUploadRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		tokens := map[string]string{}
		p.mu.Lock()
		for id, f := range body.Files {
			p.offered[id] = f
		}
		p.mu.Unlock()
		for id := range body.Files {
			tokens[id] = "token-" + id
		}
		writeNearbyJSON(w, localsend.PrepareUploadResponse{SessionID: "session-from-app", Files: tokens})
	})
	mux.HandleFunc(localsend.APIPrefix+"/upload", func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		p.mu.Lock()
		p.files[r.URL.Query().Get("fileId")] = data
		p.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc(localsend.APIPrefix+"/cancel", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	p.server = httptest.NewServer(mux)
	t.Cleanup(p.server.Close)
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(p.server.URL, "http://"))
	fmt.Sscanf(port, "%d", &p.port)
	return p
}

func writeNearbyJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func (p *nearbyPeer) self() localsend.Device {
	return localsend.Device{Alias: p.alias, Version: localsend.Version, DeviceModel: "Pixel", DeviceType: localsend.DeviceMobile,
		Fingerprint: p.fingerprint, Port: p.port, Protocol: localsend.ProtocolHTTP}
}

func (p *nearbyPeer) registerWith(t *testing.T, port int) {
	t.Helper()
	data, _ := json.Marshal(p.self())
	u := fmt.Sprintf("http://127.0.0.1:%d%s/register", port, localsend.APIPrefix)
	nearbyUntil(t, func() bool {
		res, err := http.Post(u, "application/json", bytes.NewReader(data))
		if err == nil {
			res.Body.Close()
			return res.StatusCode == http.StatusOK
		}
		return false
	}, "the peer could not register")
}

func (p *nearbyPeer) received(id string) []byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.files[id]
}

func nearbyUntil(t *testing.T, fn func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal(what)
}

func nearbyPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return port
}

func nearbyStorage(port int, dir string) map[string]string {
	s := settings{Alias: "Test Mac", NearbyPort: port, PlainHTTP: true, ReceiveDir: dir}
	data, _ := json.Marshal(map[string]any{"version": 0, "value": s})
	return map[string]string{"settings": string(data)}
}

func waitNearbyServer(t *testing.T, port int) {
	t.Helper()
	u := fmt.Sprintf("http://127.0.0.1:%d%s/info", port, localsend.APIPrefix)
	nearbyUntil(t, func() bool {
		res, err := http.Get(u)
		if err == nil {
			res.Body.Close()
			return res.StatusCode == http.StatusOK
		}
		return false
	}, "the nearby receiver did not start")
}

func TestNearbySend(t *testing.T) {
	port, dir := nearbyPort(t), t.TempDir()
	peer := newNearbyPeer(t)
	app, calls := start(t, nsgotest.Storage(nearbyStorage(port, dir)))
	waitNearbyServer(t, port)
	peer.registerWith(t, port)
	app.Press("id:nearby")
	app.WaitFor("id:nearby-devices", wait)

	file := filepath.Join(dir, "photo.txt")
	if err := os.WriteFile(file, []byte("hello nearby"), 0o600); err != nil {
		t.Fatal(err)
	}
	app.Post(func() { lastApp.add([]string{file}, false) })
	app.Press("id:nearby-device-" + peer.fingerprint)
	app.WaitFor("id:clear-nearby-target", wait)
	app.Press("id:send")
	app.WaitFor("text:What a relief!", wait)
	if len(calls) != 0 {
		t.Error("the nearby send went through croc")
	}
	var got []byte
	for _, data := range peer.files {
		got = data
	}
	if string(got) != "hello nearby" {
		t.Fatalf("received %q", got)
	}
	app.Press("id:done")
	app.Advance(flushTime)
	app.Press("id:clear-nearby-target")
	var remaining bool
	app.Post(func() { remaining = lastApp.nearby.target.GetUntracked() != nil })
	app.Settle()
	if remaining {
		t.Error("the target did not clear")
	}
}

func TestNearbyPIN(t *testing.T) {
	port, dir := nearbyPort(t), t.TempDir()
	peer := newNearbyPeer(t)
	peer.pin = "1234"
	app, _ := start(t, nsgotest.Storage(nearbyStorage(port, dir)))
	waitNearbyServer(t, port)
	peer.registerWith(t, port)
	app.Press("id:nearby")
	app.WaitFor("id:nearby-devices", wait)
	file := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(file, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	app.Post(func() { lastApp.add([]string{file}, false) })
	app.Press("id:nearby-device-" + peer.fingerprint)
	app.Press("id:send")
	app.WaitFor("id:pin-input", wait)
	app.Type("id:pin-input", "0000")
	app.Press("id:pin-submit")
	app.WaitFor("id:pin-wrong", wait)
	app.Type("id:pin-input", "1234")
	app.Press("id:pin-submit")
	app.WaitFor("text:What a relief!", wait)
}

// nearbyOffer prepares one incoming file and returns its session and token.
func nearbyOffer(t *testing.T, port int, peer *nearbyPeer, name string, size int64) (string, string) {
	t.Helper()
	info := peer.self()
	id := "file-1"
	body, _ := json.Marshal(localsend.PrepareUploadRequest{Info: info, Files: map[string]localsend.File{
		id: {ID: id, FileName: name, Size: size, FileType: "text/plain"},
	}})
	u := fmt.Sprintf("http://127.0.0.1:%d%s/prepare-upload", port, localsend.APIPrefix)
	res, err := http.Post(u, "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(res.Body)
		t.Fatalf("prepare-upload: %s: %s", res.Status, data)
	}
	var answer localsend.PrepareUploadResponse
	if err := json.NewDecoder(res.Body).Decode(&answer); err != nil {
		t.Fatal(err)
	}
	return answer.SessionID, answer.Files[id]
}

func nearbyUpload(t *testing.T, port int, session, token, content string) {
	t.Helper()
	q := url.Values{"sessionId": {session}, "fileId": {"file-1"}, "token": {token}}
	u := fmt.Sprintf("http://127.0.0.1:%d%s/upload?%s", port, localsend.APIPrefix, q.Encode())
	res, err := http.Post(u, "application/octet-stream", strings.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("upload: %s", res.Status)
	}
}

// actualReceiveDir is where the app really saves on this target; a phone's
// folder is fixed, whatever the test seeded for a desktop.
func actualReceiveDir(app *nsgotest.App, seeded string) string {
	dir := seeded
	app.Post(func() { dir = lastApp.receiveDir() })
	app.Settle()
	return dir
}

// readReceivedFile tolerates Android's MediaProvider refusing a direct read
// of shared Downloads to the test process, although the write succeeded.
func readReceivedFile(app *nsgotest.App, dir, name string) ([]byte, error) {
	data, err := os.ReadFile(filepath.Join(dir, name))
	if nsgotest.Target() == "android" && os.IsPermission(err) {
		return nil, nil
	}
	return data, err
}

func TestNearbyReceive(t *testing.T) {
	port, dir := nearbyPort(t), t.TempDir()
	peer := newNearbyPeer(t)
	app, calls := start(t, nsgotest.Storage(nearbyStorage(port, dir)))
	waitNearbyServer(t, port)
	go func() {
		session, token := nearbyOffer(t, port, peer, "note.txt", 12)
		nearbyUpload(t, port, session, token, "hello nearby")
	}()
	app.WaitFor("id:offer", wait)
	app.WaitFor("text:Test Phone", wait)
	app.Press("id:accept")
	app.WaitFor("text:Caught every drop", wait)
	data, err := readReceivedFile(app, actualReceiveDir(app, dir), "note.txt")
	if err != nil || (data != nil && string(data) != "hello nearby") {
		t.Fatalf("received %q, %v", data, err)
	}
	if len(calls) != 0 {
		t.Error("the nearby receive went through croc")
	}
}

func TestNearbyQuickSave(t *testing.T) {
	port, dir := nearbyPort(t), t.TempDir()
	peer := newNearbyPeer(t)
	app, _ := start(t, nsgotest.Storage(nearbyStorage(port, dir)))
	waitNearbyServer(t, port)
	app.Post(func() {
		lastApp.nearby.favorites.Update(func([]localsend.Device) []localsend.Device { return []localsend.Device{peer.self()} })
		lastApp.change(func(s *settings) { s.QuickSave = true })
	})
	go func() {
		session, token := nearbyOffer(t, port, peer, "note.txt", 12)
		nearbyUpload(t, port, session, token, "hello nearby")
	}()
	app.WaitFor("text:Caught every drop", wait)
	if app.Exists("id:offer") {
		t.Error("Quick Save still asked")
	}
}

func TestNearbyFolder(t *testing.T) {
	port, dir := nearbyPort(t), t.TempDir()
	peer := newNearbyPeer(t)
	app, _ := start(t, nsgotest.Storage(nearbyStorage(port, dir)))
	waitNearbyServer(t, port)
	peer.registerWith(t, port)
	app.Press("id:nearby")
	app.WaitFor("id:nearby-devices", wait)
	folder := filepath.Join(dir, "Holiday photos")
	if err := os.MkdirAll(filepath.Join(folder, "day1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "day1", "a.txt"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, ".hidden"), []byte("no"), 0o600); err != nil {
		t.Fatal(err)
	}
	app.Post(func() { lastApp.add([]string{folder}, false) })
	app.Press("id:nearby-device-" + peer.fingerprint)
	app.Press("id:send")
	app.WaitFor("text:What a relief!", wait)
	peer.mu.Lock()
	defer peer.mu.Unlock()
	var names []string
	for _, f := range peer.offered {
		names = append(names, f.FileName)
	}
	if len(names) != 1 || names[0] != "Holiday photos/day1/a.txt" {
		t.Fatalf("offered %v", names)
	}
}

func TestNearbySendTLS(t *testing.T) {
	port, dir := nearbyPort(t), t.TempDir()
	identity, err := localsend.NewIdentity()
	if err != nil {
		t.Fatal(err)
	}
	received := make(chan localsend.SessionResult, 1)
	peer, err := localsend.StartNode(localsend.NodeConfig{
		Identity: identity, Alias: func() string { return "TLS Phone" }, Port: nearbyPort(t), Addr: "127.0.0.1:0", Protocol: localsend.ProtocolHTTPS,
		DeviceModel: "Pixel", DeviceType: localsend.DeviceMobile,
		OnPrepare: func(req *localsend.IncomingRequest) {
			if !req.Accept(dir, nil) {
				t.Error("could not accept")
			}
		},
		OnSessionEnd: func(r localsend.SessionResult) { received <- r },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { peer.Stop(context.Background()) })
	target := peer.Self()
	target.IP = "127.0.0.1"
	target.LastSeen = time.Now()

	storage := nearbyStorage(port, t.TempDir())
	storage["settings"] = strings.Replace(storage["settings"], `"plainHttp":true`, `"plainHttp":false`, 1)
	app, _ := start(t, nsgotest.Storage(storage))
	app.Post(func() { lastApp.nearby.addDevice(target) })
	app.Press("id:nearby")
	app.WaitFor("id:nearby-devices", wait)
	app.WaitFor("text:Listening", wait)
	file := filepath.Join(dir, "source.txt")
	if err := os.WriteFile(file, []byte("over TLS"), 0o600); err != nil {
		t.Fatal(err)
	}
	app.Post(func() { lastApp.add([]string{file}, false) })
	app.Press("id:nearby-device-" + target.Fingerprint)
	app.Press("id:send")
	app.WaitFor("text:What a relief!", wait)
	select {
	case result := <-received:
		if result.Status != localsend.StatusCompleted {
			t.Fatalf("receive: %+v", result)
		}
	case <-time.After(wait):
		t.Fatal("the TLS peer did not finish")
	}
	data, err := os.ReadFile(filepath.Join(dir, "source.txt"))
	if err != nil || string(data) != "over TLS" {
		t.Fatalf("received %q, %v", data, err)
	}
}

func TestNearbyReceiveSelected(t *testing.T) {
	port, dir := nearbyPort(t), t.TempDir()
	peer := newNearbyPeer(t)
	app, _ := start(t, nsgotest.Storage(nearbyStorage(port, dir)))
	waitNearbyServer(t, port)
	go func() {
		body, _ := json.Marshal(localsend.PrepareUploadRequest{Info: peer.self(), Files: map[string]localsend.File{
			"file-1": {ID: "file-1", FileName: "one.txt", Size: 3, FileType: "text/plain"},
			"file-2": {ID: "file-2", FileName: "two.txt", Size: 3, FileType: "text/plain"},
		}})
		u := fmt.Sprintf("http://127.0.0.1:%d%s/prepare-upload", port, localsend.APIPrefix)
		res, err := http.Post(u, "application/json", bytes.NewReader(body))
		if err != nil {
			t.Error(err)
			return
		}
		defer res.Body.Close()
		var answer localsend.PrepareUploadResponse
		if err := json.NewDecoder(res.Body).Decode(&answer); err != nil {
			t.Error(err)
			return
		}
		if _, ok := answer.Files["file-2"]; ok {
			t.Error("the unselected file was accepted")
		}
		nearbyUpload(t, port, answer.SessionID, answer.Files["file-1"], "one")
	}()
	app.WaitFor("id:offer-check-file-2", wait)
	app.Press("id:offer-check-file-2")
	app.Press("id:accept")
	app.WaitFor("text:Caught every drop", wait)
	if _, err := os.Stat(filepath.Join(actualReceiveDir(app, dir), "two.txt")); err == nil {
		t.Error("the unselected file arrived")
	} else if !os.IsNotExist(err) && !(nsgotest.Target() == "android" && os.IsPermission(err)) {
		t.Error(err)
	}
	if data, err := readReceivedFile(app, actualReceiveDir(app, dir), "one.txt"); err != nil || (data != nil && string(data) != "one") {
		t.Fatalf("received %q, %v", data, err)
	}
}

func TestNearbyMessageSend(t *testing.T) {
	port, dir := nearbyPort(t), t.TempDir()
	peer := newNearbyPeer(t)
	app, _ := start(t, nsgotest.Storage(nearbyStorage(port, dir)))
	waitNearbyServer(t, port)
	peer.registerWith(t, port)
	app.Press("id:nearby")
	app.WaitFor("id:nearby-devices", wait)
	app.Press("id:nearby-device-" + peer.fingerprint)
	app.Press("id:kind-text")
	app.Type("id:message", "See you at eight")
	app.Press("id:send")
	app.WaitFor("text:What a relief!", wait)
	app.WaitFor("text:Sent a message", wait)
	peer.mu.Lock()
	defer peer.mu.Unlock()
	if len(peer.files) != 1 {
		t.Fatalf("got %d files", len(peer.files))
	}
	for id, data := range peer.files {
		if string(data) != "See you at eight" || peer.offered[id].Preview != "See you at eight" {
			t.Fatalf("message %q, preview %q", data, peer.offered[id].Preview)
		}
	}
}

func TestNearbyMessageReceive(t *testing.T) {
	port, dir := nearbyPort(t), t.TempDir()
	peer := newNearbyPeer(t)
	app, _ := start(t, nsgotest.Storage(nearbyStorage(port, dir)))
	waitNearbyServer(t, port)
	go func() {
		body, _ := json.Marshal(localsend.PrepareUploadRequest{Info: peer.self(), Files: map[string]localsend.File{
			"file-1": {ID: "file-1", FileName: "message.txt", Size: 16, FileType: "text/plain", Preview: "See you at eight"},
		}})
		u := fmt.Sprintf("http://127.0.0.1:%d%s/prepare-upload", port, localsend.APIPrefix)
		res, err := http.Post(u, "application/json", bytes.NewReader(body))
		if err != nil {
			t.Error(err)
			return
		}
		defer res.Body.Close()
		var answer localsend.PrepareUploadResponse
		_ = json.NewDecoder(res.Body).Decode(&answer)
		nearbyUpload(t, port, answer.SessionID, answer.Files["file-1"], "See you at eight")
	}()
	app.WaitFor("text:Receive a message?", wait)
	app.Press("id:accept")
	app.WaitFor("text:A message trickled in", wait)
	app.WaitFor("text:See you at eight", wait)
}

// skipWithoutMulticast skips where a datagram cannot come back to this
// machine, as on some Macs and CI runners. LocalSend scans there instead.
func skipWithoutMulticast(t *testing.T) {
	t.Helper()
	group := net.ParseIP(localsend.DefaultMulticastGroup).To4()
	recv, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		t.Skip(err)
	}
	defer recv.Close()
	rp := ipv4.NewPacketConn(recv)
	if err := rp.JoinGroup(nil, &net.UDPAddr{IP: group}); err != nil {
		t.Skip("cannot join multicast")
	}
	port := recv.LocalAddr().(*net.UDPAddr).Port
	send, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		t.Skip(err)
	}
	defer send.Close()
	sp := ipv4.NewPacketConn(send)
	_ = sp.SetMulticastTTL(1)
	_ = sp.SetMulticastLoopback(true)
	if _, err := sp.WriteTo([]byte("probe"), nil, &net.UDPAddr{IP: group, Port: port}); err != nil {
		t.Skip(err)
	}
	_ = recv.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, err := recv.ReadFrom(make([]byte, 64)); err != nil {
		t.Skip("multicast does not reach this machine's own sockets")
	}
}

func TestNearbyDiscovery(t *testing.T) {
	skipWithoutMulticast(t)
	port, dir := nearbyPort(t), t.TempDir()
	app, _ := start(t, nsgotest.Storage(nearbyStorage(port, dir)))
	waitNearbyServer(t, port)
	identity, err := localsend.NewIdentity()
	if err != nil {
		t.Fatal(err)
	}
	peer, err := localsend.StartNode(localsend.NodeConfig{
		Identity: identity, Alias: func() string { return "Discovered Phone" }, Port: port, Addr: "127.0.0.1:0",
		Protocol: localsend.ProtocolHTTP, DeviceModel: "Pixel", DeviceType: localsend.DeviceMobile,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { peer.Stop(context.Background()) })
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	peer.Announce(ctx)
	app.Press("id:nearby")
	app.WaitFor("id:nearby-device-"+peer.Self().Fingerprint, 15*time.Second)
}
