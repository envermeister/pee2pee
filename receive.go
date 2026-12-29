package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

func (a *app) receiveView(cx *core.Scope) core.Node {
	tools := []core.Node{
		ui.Button{Text: "Paste", Icon: lucide.ClipboardPaste, Variant: ui.ButtonSecondary, TestID: "paste", OnPress: func() {
			cx.ReadClipboard(func(text string) { a.setCode(strings.TrimSpace(text)) })
		}},
	}
	if cx.Env().CanScanCode() {
		tools = append(tools, ui.Button{Text: "Scan QR code", Icon: lucide.QrCode, Variant: ui.ButtonSecondary, TestID: "scan", OnPress: a.scan})
	}
	return centered([]core.Node{
		glyph(lucide.Droplets, 40, core.ColorAccent),
		heading("Enter the sender's code"),
		ui.Input{Value: a.code.Get, OnChange: a.setCode, OnSubmit: func(string) { a.startReceive() }, AutoFocus: !a.phone(),
			NoAutoCorrect: true, AutoCapitalize: core.AutoCapitalizeNone, ReturnKeyType: core.ReturnKeyGo,
			Placeholder: "apple-river-stone", Label: "Code", TestID: "code", Invalid: func() bool { return a.codeErr.Get() != "" },
			Style: core.Style{Width: core.Pct(100), Height: core.Pt(44), FontSize: 17, TextAlign: core.TextAlignCenter, CaretColor: core.ColorText}},
		core.Show{When: func() bool { return a.codeErr.Get() != "" }, Then: func(*core.Scope) core.Node {
			return core.Text{ContentFunc: a.codeErr.Get, LiveRegion: core.LiveRegionPolite, TestID: "code-error",
				Style: ui.TypeBody.Merge(core.Style{TextAlign: core.TextAlignCenter, Color: core.ColorDanger})}
		}},
		core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: tools},
		a.receiveDirNote(),
		a.nearbyButton(),
		a.modeNote(),
	},
		ui.Button{Text: "Receive", Size: ui.SizeLarge, Disabled: func() bool { return strings.TrimSpace(a.code.Get()) == "" },
			OnPress: a.startReceive, TestID: "receive", Style: core.Style{MinWidth: core.Pt(200)}},
	)
}

// receiveDirNote says where files go, and on a computer changes it.
func (a *app) receiveDirNote() core.Node {
	text := func() string { return "Saves to " + a.place(a.receiveDir()) }
	if a.phone() {
		return note(text())
	}
	return ui.Button{TextFunc: text, Icon: lucide.Folder, Variant: ui.ButtonGhost, Size: ui.SizeSmall, OnPress: a.pickReceiveDir, TestID: "receive-dir"}
}

func (a *app) setCode(code string) {
	a.code.Set(code)
	a.codeErr.Set("")
}

func (a *app) scan() {
	a.cx.ScanCode(core.ScanOptions{}, func(code *core.ScannedCode, err error) {
		if err != nil {
			a.toastError("The camera could not be used", err)
			return
		}
		if code != nil {
			a.setCode(code.Text)
			a.startReceive()
		}
	})
}

// receiveDir is where received files go: the user's choice, or Downloads.
func (a *app) receiveDir() string {
	if a.phone() {
		return a.phoneReceiveDir()
	}
	if dir := a.settings.Get().ReceiveDir; dir != "" {
		return dir
	}
	if dir, err := a.cx.UserDir(core.DownloadsDir); err == nil {
		return dir
	}
	return filepath.Join(a.cx.DataDir(), "Received")
}

func (a *app) pickReceiveDir() {
	a.cx.PickDirectories(core.PickDirectoriesOptions{Title: "Choose where received files go", Button: "Choose", Start: a.receiveDir()}, func(dirs []core.Directory, err error) {
		if err != nil {
			a.toastError("The folder could not be opened", err)
			return
		}
		if len(dirs) > 0 && dirs[0].Path != "" {
			a.change(func(s *settings) { s.ReceiveDir = dirs[0].Path })
		}
	})
}

// shortPath writes the home folder as a tilde.
func shortPath(p string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return p
	}
	if rest, ok := strings.CutPrefix(p, home+string(filepath.Separator)); ok {
		return filepath.Join("~", rest)
	}
	return p
}
