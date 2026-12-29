package main

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/envermeister/pee2pee/internal/localsend"
)

func (a *app) nearbyPage(cx *core.Scope) core.Node {
	return a.subpage("Nearby", core.Dynamic(func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{Gap: 16}, Children: []core.Node{
			a.nearbySelfCard(),
			a.nearbyErrorNote(),
			a.nearbyDevices(),
		}}
	}))
}

func (a *app) nearbySelfCard() core.Node {
	return core.Dynamic(func(*core.Scope) core.Node {
		s := a.nearby
		security, icon, tint := "Encrypted with mutual TLS", lucide.ShieldCheck, core.ColorSuccess
		if a.settings.Get().PlainHTTP {
			security, icon, tint = "Plain HTTP, for older devices", lucide.ShieldAlert, core.ColorWarning
		}
		status := "Starting…"
		if s.ready.Get() {
			status = "Listening"
		}
		return ui.FormSection{Title: "This device", Children: []core.Node{
			ui.FormRow{Leading: glyph(nearbyDeviceIcon(s.selfDevice()), 22, core.ColorAccent), Title: s.aliasName(),
				Detail: status + " · LocalSend " + localsend.Version + " · port " + fmt.Sprint(s.selfDevice().Port),
				Control: ui.Button{Text: "Search", Icon: lucide.RefreshCw, Variant: ui.ButtonSecondary, Size: ui.SizeSmall,
					Disabled: s.refreshing.Get, OnPress: s.refresh, TestID: "nearby-refresh"}},
			ui.FormRow{Title: security, Detail: "Compatible with LocalSend. Plain HTTP is only for older devices.",
				Control: glyph(icon, 20, tint)},
		}}
	})
}

func (a *app) nearbyErrorNote() core.Node {
	return core.Dynamic(func(*core.Scope) core.Node {
		s := a.nearby
		if s.serverErr.Get() != "" {
			return core.View{Style: core.Style{Gap: 8}, Children: []core.Node{
				note("The nearby receiver could not start: " + s.serverErr.Get()),
				ui.Button{Text: "Try again", Variant: ui.ButtonSecondary, OnPress: s.restart, TestID: "nearby-retry"},
			}}
		}
		if s.networkErr.Get() != "" {
			return note(s.networkErr.Get())
		}
		if s.refreshing.Get() {
			return core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Gap: 8}, Children: []core.Node{
				ui.Spinner{Size: 16, Label: "Searching"}, core.Text{Content: "Listening for a trickle…", Style: ui.TypeBody},
			}}
		}
		return nil
	})
}

func (a *app) nearbyDevices() core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		s := a.nearby
		devices := s.mergedDevices()
		if len(devices) == 0 {
			return core.View{Style: core.Style{AlignItems: core.AlignCenter, Gap: 12, Padding: core.Symmetric(36, 12)}, Children: []core.Node{
				flow{scene: sceneHolding, width: 110},
				heading("Anyone in here?"),
				note("No nearby devices yet. Open pee2pee or LocalSend on another device on the same Wi-Fi."),
				ui.Button{Text: "Search again", Icon: lucide.RefreshCw, Variant: ui.ButtonSecondary, OnPress: s.refresh, TestID: "nearby-search"},
			}}
		}
		rows := make([]core.Node, 0, len(devices))
		for _, d := range devices {
			d := d
			detail := d.DeviceModel
			if detail == "" {
				detail = string(d.DeviceType)
			}
			detail += " · " + d.IP
			if d.LastSeen.IsZero() {
				detail += " · offline"
			}
			row := ui.FormRow{Leading: glyph(nearbyDeviceIcon(d), 22, core.ColorTextMuted), Title: d.Alias, TitleMaxLines: 1,
				Detail: detail,
				Control: core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6}, Children: []core.Node{
					ui.IconButton{Icon: lucide.Star, Label: "Favorite " + d.Alias, TestID: "nearby-favorite-" + d.Fingerprint,
						Tint: func() core.Color { return nearbyStarColor(s, d) }, OnPress: func() { s.toggleFavorite(d) }},
					ui.Button{Text: "Send", Variant: ui.ButtonSecondary, Size: ui.SizeSmall, TestID: "nearby-device-" + d.Fingerprint,
						OnPress: func() { s.selectTarget(d) }},
				}}}
			rows = append(rows, core.View{OnFileDrop: func(urls []string) {
				s.selectTarget(d)
				a.drop(urls)
			}, Children: []core.Node{row}})
		}
		return ui.FormSection{Title: "Nearby devices", Footer: "Choose a device, then choose what to send. No code needed.",
			Children: rows, TestID: "nearby-devices"}
	})
}

func nearbyStarColor(s *nearbyService, d localsend.Device) core.Color {
	if s.favorite(d.Fingerprint) || d.Favorite {
		return core.ColorAccent
	}
	return core.ColorTextMuted
}

// nearbyTargetBanner shows where Send goes, and how to return to croc.
func (a *app) nearbyTargetBanner() core.Node {
	return core.Show{When: func() bool { return a.nearby.target.Get() != nil }, Then: func(*core.Scope) core.Node {
		target := a.nearby.target.Get()
		return ui.FormSection{Children: []core.Node{
			ui.FormRow{Leading: glyph(nearbyDeviceIcon(*target), 20, core.ColorAccent), Title: "Ready to go to " + target.Alias,
				Detail:  "LocalSend · " + target.IP,
				Control: ui.IconButton{Icon: lucide.X, Label: "Use a croc code instead", TestID: "clear-nearby-target", OnPress: a.nearby.clearTarget}},
		}}
	}}
}

// nearbyButton opens discovery from either compose screen.
func (a *app) nearbyButton() core.Node {
	return ui.Button{Text: "Nearby devices", Icon: lucide.Wifi, Variant: ui.ButtonGhost, Size: ui.SizeSmall,
		OnPress: func() { a.page.Set(pageNearby) }, TestID: "open-nearby", Style: core.Style{AlignSelf: core.AlignCenter}}
}
