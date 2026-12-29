package main

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
	"rsc.io/qr"

	"github.com/envermeister/pee2pee/internal/transfer"
)

// screen is what the home page shows.
type screen int

const (
	screenCompose screen = iota
	screenConnecting
	screenInvite
	screenOffer
	screenWords
	screenPIN
	screenProgress
	screenOutcome
)

func (a *app) currentScreen() screen {
	switch {
	case a.outcome.Get() != nil:
		return screenOutcome
	case !a.running.Get():
		return screenCompose
	case a.words.Get() != nil:
		return screenWords
	case a.pin.Get() != nil:
		return screenPIN
	case a.offer.Get() != nil:
		return screenOffer
	case a.stage.Get() >= transfer.StageMoving:
		return screenProgress
	case a.invite.Get().Code != "" && a.stage.Get() < transfer.StageConnected:
		return screenInvite
	}
	return screenConnecting
}

func (a *app) view(cx *core.Scope) core.Node {
	return core.View{
		Style:      ui.FillRest.Merge(core.Style{Background: core.ColorBackground, Color: core.ColorText, PaddingEnv: core.EnvAll(core.EnvSafeArea)}),
		OnFileDrop: a.drop,
		Children: []core.Node{
			core.Dynamic(func(cx *core.Scope) core.Node {
				switch a.page.Get() {
				case pageHistory:
					return a.subpage("History", a.historyPage(cx))
				case pageSettings:
					return a.subpage("Settings", a.settingsPage(cx))
				case pageNearby:
					return a.nearbyPage(cx)
				}
				return a.home(cx)
			}),
			ui.Toasts{Toaster: a.toaster, Placement: ui.ToastBottom, CloseLabel: "Close"},
		},
	}
}

func (a *app) home(cx *core.Scope) core.Node {
	header := core.View{Style: headerStyle, Children: []core.Node{
		core.Show{When: func() bool { return a.screen.Get() == screenCompose }, Then: func(*core.Scope) core.Node {
			return ui.Tabs[direction]{Value: a.direction.Get, OnChange: a.direction.Set, Label: "Send or receive", TestID: "direction",
				Options: []ui.Option[direction]{
					{Value: sending, Label: "Send", Icon: lucide.ArrowUp, TestID: "tab-send"},
					{Value: receiving, Label: "Receive", Icon: lucide.ArrowDown, TestID: "tab-receive"},
				}}
		}},
		core.Spacer(),
		ui.IconButton{Icon: lucide.Wifi, Label: "Nearby", Tint: ui.ColorsOf(cx).Muted, TestID: "nearby", OnPress: func() { a.page.Set(pageNearby) }},
		ui.IconButton{Icon: lucide.Clock, Label: "History", Tint: ui.ColorsOf(cx).Muted, TestID: "history", OnPress: func() { a.page.Set(pageHistory) }},
		ui.IconButton{Icon: lucide.Settings, Label: "Settings", Tint: ui.ColorsOf(cx).Muted, TestID: "settings", OnPress: func() { a.page.Set(pageSettings) }},
	}}
	return core.View{Style: ui.FillRest, Children: []core.Node{header, core.Dynamic(func(cx *core.Scope) core.Node {
		switch a.screen.Get() {
		case screenConnecting:
			return a.connectingView()
		case screenInvite:
			return a.inviteView(cx)
		case screenOffer:
			return a.offerView()
		case screenWords:
			return a.wordsView()
		case screenPIN:
			return a.pinView()
		case screenProgress:
			return a.progressView()
		case screenOutcome:
			return a.outcomeView(cx)
		}
		if a.direction.Get() == receiving {
			return a.receiveView(cx)
		}
		return a.sendView(cx)
	})}}
}

var headerStyle = core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4, FlexShrink: core.NoShrink,
	MinHeight: core.Pt(52), Padding: core.Symmetric(8, 16)}

// subpage is a page over the home page, with its title and a way back.
func (a *app) subpage(title string, body ...core.Node) core.Node {
	back := func() { a.page.Set(pageHome) }
	return core.View{Style: ui.FillRest, Children: []core.Node{
		core.View{Style: headerStyle, Children: []core.Node{
			ui.IconButton{Icon: lucide.ArrowLeft, Label: "Back", Shortcut: "escape", OnPress: back, TestID: "back"},
			core.Text{Content: title, Role: core.RoleHeader, Style: ui.TypeTitle},
		}},
		scroll(body...),
	}}
}

// scroll is a page's content, in one column no wider than reads well.
func scroll(children ...core.Node) core.Node {
	return core.Scroll{Style: ui.FillRest, Children: []core.Node{
		core.View{Style: core.Style{Width: core.Pct(100), MaxWidth: core.Pt(560), AlignSelf: core.AlignCenter, Gap: 16,
			Padding: core.Edges{Top: 4, Right: 16, Bottom: 24, Left: 16}}, Children: children},
	}}
}

// centered is a screen with one thing to say, and its buttons underneath.
func centered(body []core.Node, buttons ...core.Node) core.Node {
	return core.View{Style: ui.FillRest, Children: []core.Node{
		core.Scroll{Style: ui.FillRest, FlexContent: true, Children: []core.Node{
			core.View{Style: core.Style{FlexGrow: 1, Width: core.Pct(100), MaxWidth: core.Pt(440), AlignSelf: core.AlignCenter, AlignItems: core.AlignCenter,
				JustifyContent: core.JustifyCenter, Gap: 16, Padding: core.Symmetric(16, 24)}, Children: body},
		}},
		core.View{Style: core.Style{Direction: core.Row, JustifyContent: core.JustifyCenter, Wrap: core.Wrap, Gap: 8, FlexShrink: core.NoShrink,
			Padding: core.Edges{Top: 8, Right: 24, Bottom: 24, Left: 24}}, Children: buttons},
	}}
}

func heading(text string) core.Node {
	return core.Text{Content: text, Role: core.RoleHeader, Style: ui.TypeHeading.Merge(core.Style{TextAlign: core.TextAlignCenter})}
}

func note(text string) core.Node {
	return core.Text{Content: text, Style: ui.TypeBody.Merge(core.Style{TextAlign: core.TextAlignCenter, Color: core.ColorTextMuted})}
}

func glyph(icon func() *core.SVG, size core.Points, color core.Color) core.Node {
	return core.Icon{SVGFunc: icon, Style: core.Style{Width: core.Pt(size), Height: core.Pt(size), FlexShrink: core.NoShrink, Color: color}}
}

// modeNote reminds the user of the settings that change how files travel.
func (a *app) modeNote() core.Node {
	return core.Dynamic(func(*core.Scope) core.Node {
		if a.nearby.target.Get() != nil {
			return ui.Button{Text: "Nearby uses your local network", Icon: lucide.Wifi, Variant: ui.ButtonGhost, Size: ui.SizeSmall, TestID: "mode",
				Style: core.Style{AlignSelf: core.AlignCenter}, OnPress: func() { a.page.Set(pageNearby) }}
		}
		icon, text := lucide.EyeOff, "Hidden mode is on"
		switch s := a.settings.Get(); {
		case s.LocalOnly:
			icon, text = lucide.Wifi, "Only on this network"
		case !s.Hidden:
			return nil
		}
		return ui.Button{Text: text, Icon: icon, Variant: ui.ButtonGhost, Size: ui.SizeSmall, TestID: "mode",
			Style: core.Style{AlignSelf: core.AlignCenter}, OnPress: func() { a.page.Set(pageSettings) }}
	})
}

// qrCode draws text as a QR code, dark on light in both appearances, as many
// scanners need.
func qrCode(text string, size core.Points) core.Node {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return nil
	}
	const quiet = 4
	return core.Canvas{Label: "QR code", TestID: "qr",
		Style: core.Style{Width: core.Pt(size), Height: core.Pt(size), CornerRadius: ui.RadiusCard, Overflow: core.Hidden, Background: core.RGB(0xffffff)},
		Draw: func(d *core.Drawing, box core.Size) {
			module := float32(box.Width) / float32(code.Size+2*quiet)
			d.SetFillColor(core.RGB(0xffffff)).FillRect(0, 0, float32(box.Width), float32(box.Height))
			d.SetFillColor(core.RGB(0x000000)).BeginPath()
			for y := range code.Size {
				// Runs, so that no seams show between modules.
				for x := 0; x < code.Size; x++ {
					start := x
					for x < code.Size && code.Black(x, y) {
						x++
					}
					if x > start {
						d.Rect(float32(start+quiet)*module, float32(y+quiet)*module, float32(x-start)*module, module)
					}
				}
			}
			d.Fill()
		}}
}

func formatBytes(n int64) string {
	const unit = 1000
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	v, i := float64(n)/unit, 0
	for v >= 999.95 && i < 4 {
		v /= unit
		i++
	}
	return fmt.Sprintf("%.1f %cB", v, "KMGTP"[i])
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
