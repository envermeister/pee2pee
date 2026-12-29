package main

import (
	"errors"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/envermeister/pee2pee/internal/localsend"
	"github.com/envermeister/pee2pee/internal/transfer"
)

// The screens, for a look at the app and for the README:
//
//	nsgo test -target macos -run TestScreens
//
// writes them to .nsgo/test/screenshots/macos.

func TestScreensLight(t *testing.T) { screens(t, "light") }

func TestScreensDark(t *testing.T) { screens(t, "dark") }

func screens(t *testing.T, name string) {
	settings := `{"version":0,"value":{"appearance":"` + name + `","receiveDir":"/Users/ada/Downloads"}}`
	app, calls := start(t, nsgotest.Storage(map[string]string{"settings": settings}))
	shot := func(screen string) { app.Screenshot(name + "-" + screen) }
	// The drawing catches up with the progress in a second, on the test's clock.
	catchUp := func() {
		for range 20 {
			app.Advance(50 * time.Millisecond)
		}
	}
	shot("1-send")
	app.Press("id:kind-text")
	app.Type("id:message", "See you at eight")
	shot("2-text")
	app.Press("id:send")
	c := next(t, calls)
	c.h.Invite(transfer.Invite{Code: "apple-river-stone"})
	app.WaitFor("id:invite", wait)
	shot("3-code")
	c.h.Stage(transfer.StageMoving)
	c.h.Progress(transfer.Progress{File: "holiday/IMG_2041.jpg", Done: 640e6, Total: 1.4e9, Speed: 48e6})
	app.WaitFor("id:percent", wait)
	catchUp()
	shot("4-progress")
	c.result = transfer.Result{Files: make([]transfer.File, 128), Total: 1.4e9}
	c.end <- nil
	app.WaitFor("id:relief", wait)
	shot("5-sent")
	app.Press("id:done")
	app.Advance(flushTime)

	app.Press("id:tab-receive")
	shot("6-receive")
	app.Type("id:code", "apple-river-stone")
	app.Press("id:receive")
	c = next(t, calls)
	go func() {
		c.h.Verify(c.ctx, [2]string{"velvet", "harbor"})
		c.h.Offer(c.ctx, transfer.Offer{Total: 5.2e6, Files: []transfer.File{{Name: "holiday/IMG_2041.jpg", Size: 3.1e6}, {Name: "holiday/IMG_2042.jpg", Size: 2.1e6}}})
	}()
	app.WaitFor("id:words", wait)
	shot("7-words")
	app.Press("id:words-match")
	app.WaitFor("id:offer", wait)
	shot("8-offer")
	app.Press("id:accept")
	c.h.Stage(transfer.StageMoving)
	c.h.Progress(transfer.Progress{File: "holiday/IMG_2042.jpg", Done: 3.4e6, Total: 5.2e6, Speed: 1.1e6})
	app.WaitFor("id:percent", wait)
	catchUp()
	shot("8b-receiving")
	c.end <- &transfer.Error{Reason: transfer.ReasonDisconnected, Err: errors.New("EOF")}
	app.WaitFor("id:error", wait)
	shot("9-error")
	app.Press("id:done")
	app.Press("id:settings")
	app.Press("id:hidden")
	shot("a-settings")
	app.Press("id:back")
	app.Press("id:history")
	shot("b-history")

	app.Press("id:back")
	peer := localsend.Device{Alias: "Ada’s iPhone", DeviceModel: "iPhone", DeviceType: localsend.DeviceMobile,
		Fingerprint: "ABABABABABABABABABABABABABABABABABABABABABABABABABABABABABABABAB",
		IP:          "192.168.1.42", Port: localsend.DefaultPort, Protocol: localsend.ProtocolHTTPS, LastSeen: time.Now()}
	app.Post(func() { lastApp.nearby.addDevice(peer) })
	app.Press("id:nearby")
	shot("c-nearby")
	app.Press("id:nearby-device-" + peer.Fingerprint)
	shot("d-target")
}
