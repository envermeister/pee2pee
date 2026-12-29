package main

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/envermeister/pee2pee/internal/transfer"
)

func (a *app) cancelButton() core.Node {
	return ui.Button{Text: "Cancel", Variant: ui.ButtonSecondary, Size: ui.SizeLarge, OnPress: a.stop, TestID: "cancel"}
}

func (a *app) connectingView() core.Node {
	// What it says for fun, and what it means.
	status := func() (joke, plain string) {
		switch stage := a.stage.Get(); {
		case stage >= transfer.StageConnected && a.direction.Get() == sending:
			return "Holding it in…", "Waiting for the other side to accept"
		case stage >= transfer.StageConnected:
			return "Here it comes…", "Connected"
		case stage == transfer.StageWaiting:
			return "Listening for a trickle…", "Looking for the sender"
		}
		return "Looking for a free stall…", "Connecting"
	}
	return centered([]core.Node{
		flow{scene: sceneHolding, width: 130},
		core.Text{ContentFunc: func() string { joke, _ := status(); return joke }, Role: core.RoleHeader, Style: ui.TypeHeading},
		core.Text{ContentFunc: func() string { _, plain := status(); return plain }, TestID: "status", LiveRegion: core.LiveRegionPolite,
			Style: ui.TypeBody.Merge(core.Style{Color: core.ColorTextMuted})},
	}, a.cancelButton())
}

func (a *app) inviteView(cx *core.Scope) core.Node {
	in := a.invite.GetUntracked()
	copied := func(text, said string) func() {
		return func() {
			cx.SetClipboard(text)
			a.toast(said)
		}
	}
	hint := "Enter it in pee2pee or croc on the other device, or open the link in a browser."
	buttons := []core.Node{ui.Button{Text: "Copy code", Icon: lucide.Copy, Variant: ui.ButtonSecondary, OnPress: copied(in.Code, "Code copied"), TestID: "copy-code"}}
	if a.settings.GetUntracked().LocalOnly {
		// A browser cannot reach a sender that stays on its own network.
		hint = "Enter it in pee2pee on a computer on the same network."
	} else {
		buttons = append(buttons, ui.Button{Text: "Copy link", Icon: lucide.Link, Variant: ui.ButtonSecondary, OnPress: copied(in.String(), "Link copied"), TestID: "copy-link"})
	}
	return centered([]core.Node{
		note("Give this code to the person receiving"),
		core.Text{Content: in.Code, Selectable: core.SelectableOn, TestID: "invite", AdjustsFontSizeToFit: true, MaxLines: 1,
			Style: core.Style{FontSize: 26, LineHeight: 34, FontWeight: ui.Semibold, TextAlign: core.TextAlignCenter}},
		qrCode(in.String(), 200),
		core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: buttons},
		note(hint),
		core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8}, Children: []core.Node{
			flow{scene: sceneHolding, width: 60},
			core.Text{Content: "Holding it until the other side is ready…", TestID: "status", Style: ui.TypeLabel},
		}},
	}, a.cancelButton())
}

func (a *app) offerView() core.Node {
	q := a.offer.GetUntracked()
	title := "Receive " + plural(len(q.about.Files), "file", "files") + "?"
	body := []core.Node{glyph(lucide.Download, 28, core.ColorTextMuted)}
	if q.about.Text {
		body = append(body, heading("Receive a message?"), note(formatBytes(q.about.Total)))
	} else {
		const shown = 50
		var rows []core.Node
		for _, f := range q.about.Files[:min(shown, len(q.about.Files))] {
			row := ui.FormRow{Title: f.Name, TitleMaxLines: 1, Value: func() string { return formatBytes(f.Size) }}
			if selection := q.about.Selection; selection != nil {
				row.Leading = ui.Checkbox{Label: "Receive " + f.Name, TestID: "offer-check-" + f.ID,
					Checked: func() bool { return selection.Selected[f.ID] },
					OnChange: func(on bool) {
						selection.Selected[f.ID] = on
						a.offer.Set(&question[transfer.Offer]{about: q.about, answer: q.answer})
					}}
			}
			rows = append(rows, row)
		}
		if more := len(q.about.Files) - shown; more > 0 {
			rows = append(rows, ui.FormRow{Title: "and " + plural(more, "more file", "more files")})
		}
		from := ""
		if q.about.Peer != "" {
			from = q.about.Peer + " · "
		}
		body = append(body, heading(title), note(from+formatBytes(q.about.Total)+", saved to "+a.place(a.receiveDir())))
		if len(rows) > 0 {
			body = append(body, core.View{Style: core.Style{Width: core.Pct(100)}, Children: []core.Node{ui.FormSection{Children: rows, TestID: "offer"}}})
		}
	}
	return centered(body,
		ui.Button{Text: "Decline", Variant: ui.ButtonSecondary, Size: ui.SizeLarge, TestID: "decline", OnPress: func() {
			q.answer(false)
			a.leave()
		}},
		ui.Button{Text: "Accept", Size: ui.SizeLarge, TestID: "accept", Disabled: func() bool {
			return q.about.Selection != nil && q.about.Selection.Count() == 0
		}, OnPress: func() { q.answer(true) }},
	)
}

func (a *app) wordsView() core.Node {
	q := a.words.GetUntracked()
	return centered([]core.Node{
		glyph(lucide.ShieldCheck, 28, core.ColorTextMuted),
		heading("Do you both see these words?"),
		core.Text{Content: strings.Join(q.about[:], " "), TestID: "words", Selectable: core.SelectableOn,
			Style: core.Style{FontSize: 28, LineHeight: 36, FontWeight: ui.Semibold, TextAlign: core.TextAlignCenter}},
		note("Compare them over a call or in person. If they differ, someone may be in between."),
	},
		ui.Button{Text: "They differ", Variant: ui.ButtonSecondary, Size: ui.SizeLarge, OnPress: func() { q.answer(false) }, TestID: "words-differ"},
		ui.Button{Text: "They match", Size: ui.SizeLarge, OnPress: func() { q.answer(true) }, TestID: "words-match"},
	)
}

// pinView asks for the PIN a LocalSend receiver requires.
func (a *app) pinView() core.Node {
	q := a.pin.GetUntracked()
	value := core.NewSignal(a.cx, "")
	body := []core.Node{
		glyph(lucide.LockKeyhole, 32, core.ColorAccent),
		heading("The other side wants a PIN"),
		note("Enter the PIN " + q.peer + " shows for receiving."),
		ui.Input{Value: value.Get, OnChange: value.Set, OnSubmit: func(string) {
			if value.Get() != "" {
				q.answer(value.Get(), true)
			}
		}, AutoFocus: true, Masked: true, KeyboardType: core.KeyboardNumber, MaxLength: 12,
			Placeholder: "PIN", Label: "Receive PIN", TestID: "pin-input",
			Style: core.Style{Width: core.Pt(180), TextAlign: core.TextAlignCenter, CaretColor: core.ColorText}},
	}
	if q.wrong {
		body = append(body, core.Text{Content: "That PIN didn't work. Try again.", TestID: "pin-wrong",
			Style: ui.TypeBody.Merge(core.Style{Color: core.ColorDanger})})
	}
	return centered(body,
		ui.Button{Text: "Cancel", Variant: ui.ButtonSecondary, Size: ui.SizeLarge, TestID: "pin-cancel", OnPress: func() { q.answer("", false) }},
		ui.Button{Text: "Send", Size: ui.SizeLarge, TestID: "pin-submit", Disabled: func() bool { return value.Get() == "" },
			OnPress: func() { q.answer(value.Get(), true) }},
	)
}

func (a *app) progressView() core.Node {
	done := func() float64 {
		p := a.progress.Get()
		if p.Total <= 0 {
			return 0
		}
		return float64(p.Done) / float64(p.Total)
	}
	percent := func() string { return fmt.Sprintf("%.0f%%", done()*100) }
	picture, title := flow{scene: sceneSending, width: 300}, "Letting it flow"
	plain := "Sending"
	if a.direction.GetUntracked() == receiving {
		picture, title, plain = flow{scene: sceneReceiving, width: 220}, "Here it comes", "Receiving"
	}
	picture.done, picture.testID = done, "progress"
	picture.label = func() string { return plain + ", " + percent() }
	return centered([]core.Node{
		heading(title),
		picture,
		core.Text{TestID: "percent", ContentFunc: percent,
			Style: core.Style{FontSize: 36, LineHeight: 42, FontWeight: ui.Semibold, FontVariant: core.FontTabularNums}},
		core.Text{TestID: "speed", Style: ui.TypeBody.Merge(core.Style{FontVariant: core.FontTabularNums, Color: core.ColorTextMuted}), ContentFunc: func() string {
			p := a.progress.Get()
			parts := []string{formatBytes(p.Done) + " of " + formatBytes(p.Total)}
			if p.Speed >= 1 {
				parts = append(parts, formatBytes(int64(p.Speed))+"/s")
				if left := float64(p.Total-p.Done) / p.Speed; left >= 1 {
					parts = append(parts, formatLeft(left))
				}
			}
			return strings.Join(parts, " · ")
		}},
		core.Text{ContentFunc: func() string { return a.progress.Get().File }, MaxLines: 1, EllipsizeMode: core.EllipsizeMiddle,
			Style: ui.TypeBody.Merge(core.Style{MaxWidth: core.Pct(100), Color: core.ColorTextMuted})},
	}, a.cancelButton())
}

func formatLeft(seconds float64) string {
	switch {
	case seconds < 60:
		return fmt.Sprintf("%.0f s left", seconds)
	case seconds < 3600:
		return fmt.Sprintf("%.0f min left", seconds/60)
	case seconds < 48*3600:
		return fmt.Sprintf("%.0f h left", seconds/3600)
	}
	return "days left"
}

// leave goes back from a transfer that is over, or that the user declined,
// without hearing of it again.
func (a *app) leave() {
	a.run++
	a.cx.Batch(func() {
		a.running.Set(false)
		a.outcome.Set(nil)
	})
}

func (a *app) outcomeView(cx *core.Scope) core.Node {
	o, d := a.outcome.GetUntracked(), a.direction.GetUntracked()
	if o.err != nil {
		buttons := []core.Node{ui.Button{Text: "Back", Variant: ui.ButtonSecondary, Size: ui.SizeLarge, OnPress: a.leave, TestID: "done"}}
		retry := ui.Button{Text: "Try again", Size: ui.SizeLarge, TestID: "retry", OnPress: a.startReceive}
		if d == sending {
			retry.OnPress = a.startSend
		}
		return centered([]core.Node{
			glyph(lucide.TriangleAlert, 32, core.ColorWarning),
			heading("The stream dried up"),
			core.Text{Content: a.explain(d, o.err), TestID: "error", Selectable: core.SelectableOn,
				Style: ui.TypeBody.Merge(core.Style{TextAlign: core.TextAlignCenter, Color: core.ColorTextMuted})},
		}, append(buttons, retry)...)
	}

	done := ui.Button{Text: "Done", Size: ui.SizeLarge, OnPress: a.leave, TestID: "done"}
	full := func() float64 { return 1 }
	res := o.result
	switch {
	case d == sending:
		flushing := core.NewSignal(cx, false)
		done.Text, done.Label = "Flush", "Done"
		done.OnPress = func() {
			if cx.Env().ReduceMotion() {
				a.leave()
				return
			}
			flushing.Set(true)
			cx.AfterFunc(flushTime, func() {
				if a.outcome.GetUntracked() == o {
					a.leave()
				}
			})
		}
		return centered([]core.Node{
			flow{scene: sceneSending, width: 300, done: full, over: true, flushing: flushing.Get, testID: "relief"},
			heading("What a relief!"), note("Sent " + summary(res)),
		}, done)
	case res.Text != "":
		buttons := []core.Node{ui.Button{Text: "Copy", Icon: lucide.Copy, Variant: ui.ButtonSecondary, Size: ui.SizeLarge, TestID: "copy-text", OnPress: func() {
			cx.SetClipboard(res.Text)
			a.toast("Message copied")
		}}}
		if link, ok := webLink(res.Text); ok {
			buttons = append(buttons, ui.Button{Text: "Open link", Variant: ui.ButtonSecondary, Size: ui.SizeLarge, TestID: "open-link", OnPress: func() { cx.OpenURL(link, nil) }})
		}
		return centered([]core.Node{heading("A message trickled in"),
			core.View{Style: ui.CardStyle.Merge(core.Style{Width: core.Pct(100), Padding: core.All(16)}), Children: []core.Node{
				core.Text{Content: res.Text, Selectable: core.SelectableOn, TestID: "text", Style: ui.TypeBody},
			}},
		}, append(buttons, done)...)
	}
	saved := res.Path
	if len(res.Files) > 1 && saved != a.receiveDir() {
		saved = filepath.Dir(saved) // of the first one
	}
	buttons := []core.Node{done}
	if a.canReveal() {
		buttons = []core.Node{ui.Button{Text: revealLabel(cx), Icon: lucide.FolderOpen, Variant: ui.ButtonSecondary, Size: ui.SizeLarge, TestID: "reveal",
			OnPress: func() { a.reveal(res.Path) }}, done}
	}
	return centered([]core.Node{
		flow{scene: sceneReceiving, width: 200, done: full, over: true},
		heading("Caught every drop"), note("Received " + summary(res)), note("Saved to " + a.place(saved)),
	}, buttons...)
}

func (a *app) reveal(path string) {
	if a.phone() {
		a.cx.OpenURL(filesURL(path), nil)
		return
	}
	a.cx.RevealFile(path, func(err error) {
		if err != nil {
			a.toastError("The folder could not be opened", err)
		}
	})
}

func revealLabel(cx *core.Scope) string {
	switch cx.Env().OS() {
	case core.OSMacOS:
		return "Show in Finder"
	case core.OSWindows:
		return "Show in Explorer"
	case core.OSIOS:
		return "Show in Files"
	}
	return "Show in folder"
}

func summary(res transfer.Result) string {
	if len(res.Files) == 1 && res.Text == "" && !strings.HasPrefix(res.Files[0].Name, "croc-stdin-") {
		return res.Files[0].Name + " · " + formatBytes(res.Total)
	}
	if len(res.Files) == 1 {
		return "a message · " + formatBytes(res.Total)
	}
	return plural(len(res.Files), "file", "files") + " · " + formatBytes(res.Total)
}

// webLink is text as an address a browser may open, when that is all it is.
func webLink(text string) (string, bool) {
	text = strings.TrimSpace(text)
	u, err := url.Parse(text)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || strings.ContainsAny(text, " \t\r\n") {
		return "", false
	}
	return text, true
}

// explain says why a transfer ended, and what to do about it.
func (a *app) explain(d direction, err error) string {
	s := a.settings.GetUntracked()
	if a.nearby.target.GetUntracked() != nil {
		switch transfer.ReasonOf(err) {
		case transfer.ReasonNotReady:
			return "The nearby receiver isn't running. Turn Nearby discovery on in Settings, or open it again and try once more."
		case transfer.ReasonPassword:
			return "The nearby device needs a PIN. Ask its owner for it and try again."
		}
	}
	switch transfer.ReasonOf(err) {
	case transfer.ReasonCancelled:
		return "The transfer was cancelled."
	case transfer.ReasonDeclined:
		if d == sending {
			return "The other side declined or cancelled."
		}
		return "The sender cancelled."
	case transfer.ReasonWrongCode:
		if d == sending {
			return "Someone tried a wrong code, so this one was dropped. Send again to get a new code."
		}
		return "The code didn't match. Ask the sender for a new one."
	case transfer.ReasonNotReady:
		if s.LocalOnly {
			return "No sender with this code was found on this network. Check the code, and that both devices are on the same network."
		}
		return "Nobody is sending with this code yet. Check the code, and that the sender is waiting."
	case transfer.ReasonCodeInUse:
		return "This code is already in use. Ask the sender for a new one."
	case transfer.ReasonNotVerified:
		return "The words didn't match, so nothing was sent."
	case transfer.ReasonNoVerify:
		return "The other side's app can't compare words. Update it, or turn off word comparison in settings."
	case transfer.ReasonProxy:
		return "Hidden mode is on, but no proxy answers at " + s.proxy() + ". Start Tor, or turn hidden mode off in settings. Nothing was sent."
	case transfer.ReasonHiddenRelay:
		return "This relay would reveal your IP address, so hidden mode can't use it."
	case transfer.ReasonRelay:
		return "The relay can't be reached. Check your internet connection."
	case transfer.ReasonPassword:
		return "The relay didn't accept the password. Check it in settings."
	case transfer.ReasonDisconnected:
		return "The connection was lost."
	case transfer.ReasonSameNames:
		return "Two of the items have the same name. Rename one of them, or send them one at a time."
	case transfer.ReasonBusy:
		return "The other device is busy with another transfer. Try again in a moment."
	case transfer.ReasonChecksum:
		return "A file didn't match its SHA-256 checksum, so it was not kept. Send it again."
	}
	return err.Error()
}

// record is a finished transfer as the history keeps it. It holds no codes and
// no messages.
type record struct {
	Time      time.Time `json:"time"`
	Direction direction `json:"direction"`
	Summary   string    `json:"summary"`
	Path      string    `json:"path,omitempty"`
}
