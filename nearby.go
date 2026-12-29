package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"

	"github.com/envermeister/pee2pee/internal/localsend"
	"github.com/envermeister/pee2pee/internal/transfer"
)

// nearbyService is the LocalSend node: discovery, favorites and the receive
// sessions. croc stays in internal/transfer; this is the second transport.
type nearbyService struct {
	a *app

	nodeMu     sync.Mutex
	node       *localsend.Node
	generation int

	identityDir   string
	tempDir       string
	model         string
	dtype         localsend.DeviceType
	fallbackAlias string
	alias         atomic.Value // string
	pin           atomic.Value // string

	ready      *core.Signal[bool]
	refreshing *core.Signal[bool]
	serverErr  *core.Signal[string]
	networkErr *core.Signal[string]
	devices    *core.Signal[[]localsend.Device]
	favorites  *core.Persisted[[]localsend.Device]
	target     *core.Signal[*localsend.Device]
	portDraft  *core.Signal[string]

	sessions map[string]*localSession
}

// localSession joins a receive to the progress and result its server sends.
type localSession struct {
	req      *localsend.IncomingRequest
	done     chan localsend.SessionResult
	total    int64
	lastAt   time.Time
	lastDone int64
	received map[string]int64
	handler  transfer.Handler
}

func newNearby(a *app) *nearbyService {
	s := &nearbyService{a: a,
		ready:      core.NewSignal(a.cx, false),
		refreshing: core.NewSignal(a.cx, false),
		serverErr:  core.NewSignal(a.cx, ""),
		networkErr: core.NewSignal(a.cx, ""),
		devices:    core.NewSignalFunc(a.cx, []localsend.Device(nil), nil),
		favorites:  core.NewPersisted(a.cx, "nearby-favorites", []localsend.Device(nil), core.PersistOptions{}),
		target:     core.NewSignal[*localsend.Device](a.cx, nil),
		portDraft:  core.NewSignal(a.cx, strconv.Itoa(a.nearbyPort())),
		sessions:   map[string]*localSession{},
	}
	s.model, s.dtype = nearbyProfile(a.cx)
	s.fallbackAlias = defaultAlias(a.cx)
	s.identityDir = filepath.Join(a.cx.DataDir(), "localsend-identity")
	if a.cx.DataDir() == "" {
		if dir, err := os.MkdirTemp("", "pee2pee-localsend-*"); err == nil {
			s.identityDir, s.tempDir = dir, dir
		}
	}
	s.alias.Store(a.settings.GetUntracked().Alias)
	s.pin.Store(a.settings.GetUntracked().ReceivePIN)
	return s
}

func (a *app) nearbyPort() int {
	if p := a.settings.GetUntracked().NearbyPort; p >= 1 && p <= 65535 {
		return p
	}
	return localsend.DefaultPort
}

func (a *app) nearbyProtocol() localsend.Protocol {
	if a.settings.GetUntracked().PlainHTTP {
		return localsend.ProtocolHTTP
	}
	return localsend.ProtocolHTTPS
}

// startNearby starts receiving and discovering in the background.
func (s *nearbyService) start() { s.restart() }

// restart replaces the node after a network setting changed.
func (s *nearbyService) restart() {
	s.nodeMu.Lock()
	s.generation++
	gen := s.generation
	old := s.node
	s.node = nil
	s.nodeMu.Unlock()
	s.ready.Set(false)
	s.serverErr.Set("")
	port, protocol := s.a.nearbyPort(), s.a.nearbyProtocol()
	verify := !s.a.settings.GetUntracked().SkipChecksum
	if s.a.settings.GetUntracked().NearbyDisabled {
		if old != nil {
			go old.Stop(context.Background())
		}
		return
	}
	go func() {
		if old != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			old.Stop(ctx)
			cancel()
		}
		identity, err := localsend.LoadIdentity(s.identityDir)
		if err != nil {
			s.a.cx.Post(func() { s.serverErr.Set(err.Error()) })
			return
		}
		node, err := localsend.StartNode(localsend.NodeConfig{
			Identity: identity, Alias: s.aliasName, Port: port, Protocol: protocol,
			DeviceModel: s.model, DeviceType: s.dtype, PIN: s.pinCode,
			VerifyChecksums: verify,
			OnRegister:      func(d localsend.Device) { s.a.cx.Post(func() { s.addDevice(d) }) },
			OnDevice:        func(d localsend.Device) { s.a.cx.Post(func() { s.addDevice(d) }) },
			OnPrepare:       func(r *localsend.IncomingRequest) { s.a.cx.Post(func() { s.prepare(r) }) },
			OnProgress:      func(p localsend.Progress) { s.a.cx.Post(func() { s.receiveProgress(p) }) },
			OnSessionEnd:    func(r localsend.SessionResult) { s.a.cx.Post(func() { s.receiveDone(r) }) },
			OnError:         func(err error) { s.a.cx.Post(func() { s.networkErr.Set(err.Error()) }) },
		})
		if err != nil {
			s.a.cx.Post(func() { s.serverErr.Set(err.Error()) })
			return
		}
		s.a.cx.Post(func() {
			s.nodeMu.Lock()
			if gen != s.generation {
				s.nodeMu.Unlock()
				go node.Stop(context.Background())
				return
			}
			s.node = node
			s.nodeMu.Unlock()
			s.ready.Set(true)
			if node.DiscoveryErr != nil {
				s.networkErr.Set(node.DiscoveryErr.Error())
			}
			favorites := append([]localsend.Device(nil), s.favorites.GetUntracked()...)
			go s.discover(node, gen, favorites)
		})
	}()
}

func (s *nearbyService) stop() {
	s.nodeMu.Lock()
	node := s.node
	s.node = nil
	s.generation++
	s.nodeMu.Unlock()
	if s.tempDir != "" {
		defer os.RemoveAll(s.tempDir)
	}
	if node != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		node.Stop(ctx)
	}
}

func (s *nearbyService) currentNode() *localsend.Node {
	s.nodeMu.Lock()
	defer s.nodeMu.Unlock()
	return s.node
}

func (s *nearbyService) aliasName() string {
	name, _ := s.alias.Load().(string)
	if strings.TrimSpace(name) == "" {
		return s.fallbackAlias
	}
	return name
}

func (s *nearbyService) pinCode() string {
	pin, _ := s.pin.Load().(string)
	return pin
}

// settingsChanged keeps the node's alias and PIN live, and restarts it only
// when the wire protocol itself changed.
func (s *nearbyService) settingsChanged(before, after settings) {
	s.alias.Store(after.Alias)
	s.pin.Store(after.ReceivePIN)
	if before.NearbyPort != after.NearbyPort || before.PlainHTTP != after.PlainHTTP ||
		before.SkipChecksum != after.SkipChecksum || before.NearbyDisabled != after.NearbyDisabled {
		s.restart()
	}
}

func (s *nearbyService) discover(node *localsend.Node, gen int, favorites []localsend.Device) {
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	node.Announce(ctx)
	for _, f := range favorites {
		if f.IP == "" || ctx.Err() != nil {
			continue
		}
		probe, stop := context.WithTimeout(ctx, 3*time.Second)
		_, _ = node.Probe(probe, f.IP, f.Port, f.Protocol)
		stop()
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(3 * time.Second):
	}
	s.a.cx.Post(func() {
		s.nodeMu.Lock()
		current := gen == s.generation
		s.nodeMu.Unlock()
		if current && len(s.devices.GetUntracked()) == 0 {
			s.refresh()
		}
	})
}

// refresh announces, probes favorites and scans the local networks.
func (s *nearbyService) refresh() {
	if s.refreshing.Get() {
		return
	}
	node := s.currentNode()
	if node == nil {
		return
	}
	favorites := append([]localsend.Device(nil), s.favorites.GetUntracked()...)
	s.refreshing.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
		defer cancel()
		node.Announce(ctx)
		for _, f := range favorites {
			if f.IP == "" || ctx.Err() != nil {
				continue
			}
			probe, stop := context.WithTimeout(ctx, 3*time.Second)
			_, _ = node.Probe(probe, f.IP, f.Port, f.Protocol)
			stop()
		}
		node.Scan(ctx)
		s.a.cx.Post(func() { s.refreshing.Set(false) })
	}()
}

func (s *nearbyService) addDevice(d localsend.Device) {
	if d.Fingerprint == "" || d.IP == "" || s.isSelf(d) {
		return
	}
	if d.LastSeen.IsZero() {
		d.LastSeen = time.Now()
	}
	list := s.devices.GetUntracked()
	for i := range list {
		if strings.EqualFold(list[i].Fingerprint, d.Fingerprint) {
			if sameNearbyDevice(list[i], d) {
				return
			}
			next := slices.Clone(list)
			next[i] = d
			s.devices.Set(next)
			return
		}
	}
	s.devices.Set(append(slices.Clone(list), d))
}

func sameNearbyDevice(x, y localsend.Device) bool {
	x.LastSeen, y.LastSeen = time.Time{}, time.Time{}
	return x == y
}

func (s *nearbyService) isSelf(d localsend.Device) bool {
	node := s.currentNode()
	if node == nil {
		return false
	}
	return strings.EqualFold(d.Fingerprint, node.Self().Fingerprint) ||
		strings.EqualFold(d.Fingerprint, node.Identity().HTTPFingerprint)
}

func (s *nearbyService) favorite(fingerprint string) bool {
	for _, f := range s.favorites.GetUntracked() {
		if strings.EqualFold(f.Fingerprint, fingerprint) {
			return true
		}
	}
	return false
}

func (s *nearbyService) toggleFavorite(d localsend.Device) {
	found := false
	list := s.favorites.GetUntracked()
	out := make([]localsend.Device, 0, len(list)+1)
	for _, f := range list {
		if strings.EqualFold(f.Fingerprint, d.Fingerprint) {
			found = true
			continue
		}
		out = append(out, f)
	}
	if !found {
		out = append(out, d)
	}
	if err := s.favorites.Update(func([]localsend.Device) []localsend.Device { return out }); err != nil {
		s.a.toastError("The favorite could not be saved", err)
	}
}

// mergedDevices lists favorites first, then online devices, then by name.
func (s *nearbyService) mergedDevices() []localsend.Device {
	discovered := s.devices.Get()
	byFP := map[string]localsend.Device{}
	for _, d := range discovered {
		byFP[strings.ToUpper(d.Fingerprint)] = d
	}
	var out []localsend.Device
	seen := map[string]bool{}
	for _, f := range s.favorites.Get() {
		key := strings.ToUpper(f.Fingerprint)
		d, online := byFP[key]
		if !online {
			d = f
		}
		d.Favorite = true
		out = append(out, d)
		seen[key] = true
	}
	for _, d := range discovered {
		if !seen[strings.ToUpper(d.Fingerprint)] {
			out = append(out, d)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Favorite != out[j].Favorite {
			return out[i].Favorite
		}
		if !out[i].LastSeen.IsZero() != !out[j].LastSeen.IsZero() {
			return !out[i].LastSeen.IsZero()
		}
		return strings.ToLower(out[i].Alias) < strings.ToLower(out[j].Alias)
	})
	return out
}

// selectTarget sends the next transfer to d with LocalSend, without a code.
func (s *nearbyService) selectTarget(d localsend.Device) {
	if s.a.running.GetUntracked() {
		s.a.toast("One stream at a time. Finish or cancel this one first.")
		return
	}
	s.target.Set(&d)
	s.a.cx.Batch(func() {
		s.a.page.Set(pageHome)
		s.a.outcome.Set(nil)
		s.a.direction.Set(sending)
	})
}

func (s *nearbyService) clearTarget() { s.target.Set(nil) }

func (s *nearbyService) selfDevice() localsend.Device {
	if node := s.currentNode(); node != nil {
		return node.Self()
	}
	return localsend.Device{Alias: s.aliasName(), Version: localsend.Version, DeviceModel: s.model,
		DeviceType: s.dtype, Port: s.a.nearbyPort(), Protocol: s.a.nearbyProtocol()}
}

func nearbyProfile(cx *core.Scope) (string, localsend.DeviceType) {
	switch cx.Env().OS() {
	case core.OSMacOS:
		return "macOS", localsend.DeviceDesktop
	case core.OSWindows:
		return "Windows", localsend.DeviceDesktop
	case core.OSLinux:
		return "Linux", localsend.DeviceDesktop
	case core.OSIOS:
		return "iOS", localsend.DeviceMobile
	case core.OSAndroid:
		return "Android", localsend.DeviceMobile
	}
	return runtime.GOOS, localsend.DeviceDesktop
}

func defaultAlias(cx *core.Scope) string {
	switch cx.Env().OS() {
	case core.OSIOS:
		return "This iPhone"
	case core.OSAndroid:
		return "This Android"
	}
	if host, err := os.Hostname(); err == nil && host != "" && host != "localhost" {
		return strings.TrimSuffix(host, ".local")
	}
	return "This device"
}

func shortFingerprint(fingerprint string) string {
	fp := strings.ToUpper(fingerprint)
	if len(fp) > 16 {
		fp = fp[:16]
	}
	var parts []string
	for len(fp) > 4 {
		parts = append(parts, fp[:4])
		fp = fp[4:]
	}
	if fp != "" {
		parts = append(parts, fp)
	}
	return strings.Join(parts, " ")
}

func nearbyDeviceIcon(d localsend.Device) func() *core.SVG {
	switch d.DeviceType {
	case localsend.DeviceMobile:
		return lucideSmartphone
	case localsend.DeviceWeb:
		return lucideGlobe
	case localsend.DeviceServer, localsend.DeviceHeadless:
		return lucideServer
	}
	if strings.Contains(strings.ToLower(d.DeviceModel), "mac") {
		return lucideLaptop
	}
	return lucideMonitor
}

// Small aliases keep the device UI's icon choice readable.
var (
	lucideSmartphone = lucide.Smartphone
	lucideGlobe      = lucide.Globe
	lucideServer     = lucide.Server
	lucideLaptop     = lucide.Laptop
	lucideMonitor    = lucide.Monitor
)

func applyNearbyPort(s *nearbyService, value string) {
	port, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || port < 1 || port > 65535 {
		s.a.toast("The port must be a number from 1 to 65535")
		return
	}
	s.portDraft.Set(strconv.Itoa(port))
	s.a.change(func(st *settings) { st.NearbyPort = port })
}

func sanitizePIN(value string) string {
	var b strings.Builder
	for _, r := range value {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if len(out) > 12 {
		out = out[:12]
	}
	return out
}
