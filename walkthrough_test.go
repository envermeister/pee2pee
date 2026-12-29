package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/envermeister/pee2pee/internal/transfer"
)

// tool/walkthrough.sh turns the pictures these take of both sides of a transfer
// into the README's GIF. The two run one after the other, on the same timeline.

const (
	framesPerSecond = 12.5
	tourWidth       = 400
	tourHeight      = 580
	tourCode        = "apple-river-stone"
	tourSize        = 184_300_000
)

// When things happen, in seconds.
const (
	tourDrop    = 1.6
	tourSend    = 3.0
	tourInvite  = 3.4
	tourType    = 5.0
	tourReceive = 6.9
	tourOffer   = 7.4
	tourAccept  = 8.8
	tourFlow    = 9.0
	tourDone    = 14.2
	tourFlush   = 15.6
	tourEnd     = 17.2
)

// tour is one side of the walkthrough.
type tour struct {
	*testing.T
	app    *nsgotest.App
	calls  chan *call
	name   string
	frame  int
	Clicks []click
}

// click is where the mouse is pressed, in points.
type click struct{ At, X, Y float64 }

func newTour(t *testing.T, name string) *tour {
	if os.Getenv("WALKTHROUGH") == "" {
		t.Skip("run tool/walkthrough.sh")
	}
	app, calls := start(t, nsgotest.Size(tourWidth, tourHeight), nsgotest.Storage(map[string]string{
		"settings": `{"version":0,"value":{"appearance":"light","receiveDir":"` + tourFolder(t) + `"}}`,
	}))
	return &tour{T: t, app: app, calls: calls, name: name}
}

// tourFolder shows as ~/Downloads.
func tourFolder(t *testing.T) string {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(home, "Downloads")
}

// press clicks and takes the mouse away again.
func (o *tour) press(selector string) {
	o.app.Press(selector)
	o.app.HoverOut()
}

// until takes pictures up to at seconds. each, if any, runs before every one.
func (o *tour) until(at float64, each func(now float64)) {
	for ; float64(o.frame) < at*framesPerSecond; o.frame++ {
		if each != nil {
			each(float64(o.frame) / framesPerSecond)
		}
		// Whole frames of the display's 60, 12.5 times a second.
		o.app.Advance(time.Second * 2 / 25)
		o.app.Screenshot(fmt.Sprintf("tour/%s-%03d", o.name, o.frame))
	}
}

// aim says where the next click lands, so that the pointer can travel there.
func (o *tour) aim(at float64, selector string) {
	v := o.app.Find(selector)
	c := click{At: at, X: float64(v.Frame.Size.Width) / 2, Y: float64(v.Frame.Size.Height) / 2}
	for ; v != nil; v = v.Parent {
		c.X += float64(v.Frame.Origin.X)
		c.Y += float64(v.Frame.Origin.Y)
	}
	o.Clicks = append(o.Clicks, c)
}

func (o *tour) save() {
	data, err := json.Marshal(o.Clicks)
	if err != nil {
		o.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(os.Getenv("WALKTHROUGH"), o.name+".json"), data, 0o644); err != nil {
		o.Fatal(err)
	}
}

// flows is how much has been sent at now: it dries up for a moment on the way.
func flows(h transfer.Handler) func(now float64) {
	return func(now float64) {
		part := (now - tourFlow) / (tourDone - tourFlow)
		switch {
		case part < 0.4:
			part *= 1.45
		case part < 0.78:
			part = 0.58
		default:
			part = 0.58 + (part-0.78)*1.91
		}
		h.Progress(transfer.Progress{File: "Holiday photos/IMG_2041.jpg", Done: int64(tourSize * min(part, 1)), Total: tourSize, Speed: 32e6})
	}
}

func tourResult(t *testing.T) transfer.Result {
	return transfer.Result{Files: make([]transfer.File, 4), Total: tourSize, Path: filepath.Join(tourFolder(t), "Holiday photos")}
}

func TestWalkthroughSender(t *testing.T) {
	o := newTour(t, "sender")
	folder := filepath.Join(t.TempDir(), "Holiday photos")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	o.app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory { return []core.Directory{{Path: folder}} }
	o.aim(tourDrop, "text:Gotta go?")
	o.aim(tourSend, "id:send")
	o.until(tourDrop, nil)
	o.press("id:pick-folder")
	o.until(tourSend, nil)
	o.press("id:send")
	c := next(t, o.calls)
	o.until(tourInvite, nil)
	c.h.Invite(transfer.Invite{Code: tourCode})
	c.h.Stage(transfer.StageWaiting)
	o.app.WaitFor("id:invite", wait)
	o.until(tourOffer, nil)
	c.h.Stage(transfer.StageConnected)
	o.app.WaitFor("id:status", wait)
	o.until(tourFlow, nil)
	c.h.Stage(transfer.StageMoving)
	o.until(tourDone, flows(c.h))
	c.result = tourResult(t)
	c.end <- nil
	o.app.WaitFor("id:done", wait)
	o.aim(tourFlush, "id:done")
	o.until(tourFlush, nil)
	o.press("id:done")
	o.until(tourEnd, nil)
	o.save()
}

func TestWalkthroughReceiver(t *testing.T) {
	o := newTour(t, "receiver")
	o.press("id:tab-receive")
	o.aim(tourType-0.2, "id:code")
	o.aim(tourReceive, "id:receive")
	typed := 0
	o.until(tourReceive, func(now float64) {
		for typed < len(tourCode) && now >= tourType+float64(typed)*0.08 {
			typed++
			o.app.Type("id:code", tourCode[typed-1:typed])
		}
	})
	o.press("id:receive")
	c := next(t, o.calls)
	c.h.Stage(transfer.StageWaiting)
	o.until(tourOffer, nil)
	c.h.Stage(transfer.StageConnected)
	ctx, stop := context.WithCancel(c.ctx)
	defer stop()
	go c.h.Offer(ctx, transfer.Offer{Total: tourSize, Files: []transfer.File{
		{Name: "Holiday photos/IMG_2041.jpg", Size: 4_812_000},
		{Name: "Holiday photos/IMG_2042.jpg", Size: 5_130_000},
		{Name: "Holiday photos/IMG_2043.jpg", Size: 3_977_000},
		{Name: "Holiday photos/beach.mp4", Size: tourSize - 13_919_000},
	}})
	o.app.WaitFor("id:accept", wait)
	o.aim(tourAccept, "id:accept")
	o.until(tourAccept, nil)
	o.press("id:accept")
	o.until(tourFlow, nil)
	c.h.Stage(transfer.StageMoving)
	o.until(tourDone, flows(c.h))
	c.result = tourResult(t)
	c.end <- nil
	o.app.WaitFor("id:done", wait)
	o.until(tourEnd, nil)
	o.save()
}
