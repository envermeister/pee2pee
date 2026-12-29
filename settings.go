package main

import (
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/envermeister/pee2pee/internal/transfer"
)

type settings struct {
	ReceiveDir string `json:"receiveDir,omitempty"`
	Appearance string `json:"appearance,omitempty"` // light, dark or the system's
	Hidden     bool   `json:"hidden,omitempty"`
	Proxy      string `json:"proxy,omitempty"`
	LocalOnly  bool   `json:"localOnly,omitempty"`
	Verify     bool   `json:"verify,omitempty"`
	NoHistory  bool   `json:"noHistory,omitempty"`
	Relay      string `json:"relay,omitempty"`
}

func (s settings) proxy() string {
	if s.Proxy == "" {
		return transfer.DefaultProxy
	}
	return s.Proxy
}

func (a *app) change(edit func(s *settings)) {
	err := a.settings.Update(func(s settings) settings {
		edit(&s)
		return s
	})
	if err != nil {
		a.toastError("The settings could not be saved", err)
	}
}

const relayPasswordKey = "relay-password"

// loadRelayPassword leaves the secure store alone until the user has a relay,
// as reading it can make the system ask for permission.
func (a *app) loadRelayPassword() {
	if a.settings.GetUntracked().Relay == "" {
		return
	}
	secrets := a.cx.Secrets()
	go func() {
		password, _, err := secrets.Get(relayPasswordKey)
		a.cx.Post(func() {
			if err != nil {
				a.toastError("The relay's password could not be read", err)
				return
			}
			a.relayPassword.Set(password)
		})
	}()
}

func (a *app) saveRelayPassword() {
	secrets, password := a.cx.Secrets(), a.relayPassword.GetUntracked()
	go func() {
		var err error
		if password == "" {
			err = secrets.Delete(relayPasswordKey)
		} else {
			err = secrets.Set(relayPasswordKey, password)
		}
		if err != nil {
			a.cx.Post(func() { a.toastError("The relay's password could not be saved", err) })
		}
	}()
}

func (a *app) settingsPage(cx *core.Scope) core.Node {
	toggle := func(title, detail, id string, on func(settings) bool, set func(s *settings, on bool)) core.Node {
		return ui.FormRow{Title: title, Detail: detail, Control: ui.Switch{Label: title, TestID: id,
			Checked:  func() bool { return on(a.settings.Get()) },
			OnChange: func(on bool) { a.change(func(s *settings) { set(s, on) }) },
		}}
	}
	saveTo := ui.FormRow{Title: "Save received files to", DetailFunc: func() string { return a.place(a.receiveDir()) }}
	if !a.phone() {
		saveTo.Control = ui.Button{Text: "Change", Variant: ui.ButtonSecondary, Size: ui.SizeSmall, OnPress: a.pickReceiveDir, TestID: "settings-receive-dir"}
	}
	var localOnly core.Node
	if !a.phone() {
		// Phones don't let apps look for other devices the way croc does.
		localOnly = toggle("Local network only", "Never uses the internet. Both devices must be computers on the same network.", "local-only",
			func(s settings) bool { return s.LocalOnly },
			func(s *settings, on bool) { s.LocalOnly, s.Hidden = on, s.Hidden && !on })
	}
	return core.View{Style: core.Style{Gap: 24}, Children: []core.Node{
		ui.FormSection{Title: "General", Children: []core.Node{
			saveTo,
			ui.FormRow{Title: "Appearance", Control: ui.Select[string]{Label: "Appearance", TestID: "appearance",
				Options:  []ui.Option[string]{{Value: "", Label: "System"}, {Value: "light", Label: "Light"}, {Value: "dark", Label: "Dark"}},
				Value:    func() string { return a.settings.Get().Appearance },
				OnChange: func(v string) { a.change(func(s *settings) { s.Appearance = v }) },
				Style:    core.Style{Width: core.Pt(120)}}},
		}},
		ui.FormSection{Title: "Privacy",
			Footer: "Files are always end-to-end encrypted. Without hidden mode, the relay and the other side can see your IP address.",
			Children: []core.Node{
				toggle("Hidden mode", "Hides your IP address by sending everything through Tor. Slower, and Tor must be running.", "hidden",
					func(s settings) bool { return s.Hidden },
					func(s *settings, on bool) { s.Hidden, s.LocalOnly = on, s.LocalOnly && !on }),
				core.Show{When: func() bool { return a.settings.Get().Hidden }, Then: func(*core.Scope) core.Node {
					return ui.FormField{Title: "SOCKS5 proxy", TestID: "proxy", Input: base.Input{
						Value:       func() string { return a.settings.Get().Proxy },
						OnChange:    func(v string) { a.change(func(s *settings) { s.Proxy = v }) },
						Placeholder: transfer.DefaultProxy, NoAutoCorrect: true, AutoCapitalize: core.AutoCapitalizeNone}}
				}},
				localOnly,
				toggle("Compare words", "Both sides confirm two words before anything is sent, which proves nobody is in between.", "verify",
					func(s settings) bool { return s.Verify },
					func(s *settings, on bool) { s.Verify = on }),
				toggle("Keep history", "A list of finished transfers, only on this device.", "keep-history",
					func(s settings) bool { return !s.NoHistory },
					func(s *settings, on bool) {
						s.NoHistory = !on
						if !on {
							a.history.Reset()
						}
					}),
			}},
		ui.FormSection{Title: "Relay",
			FooterFunc: func() string {
				if _, err := transfer.NormalizeRelay(a.settings.Get().Relay); err != nil {
					return "This address can't be used: " + err.Error() + "."
				}
				return "A relay connects devices that can't reach each other. Leave it empty to use croc's public ones."
			},
			Children: []core.Node{
				ui.FormField{Title: "Address", TestID: "relay", Input: base.Input{
					Value:       func() string { return a.settings.Get().Relay },
					OnChange:    func(v string) { a.change(func(s *settings) { s.Relay = v }) },
					Placeholder: "Public relays", NoAutoCorrect: true, AutoCapitalize: core.AutoCapitalizeNone}},
				core.Show{When: func() bool { return a.settings.Get().Relay != "" }, Then: func(*core.Scope) core.Node {
					return ui.FormField{Title: "Password", TestID: "relay-password", Input: base.Input{
						Value: a.relayPassword.Get, OnChange: a.relayPassword.Set, OnBlur: a.saveRelayPassword,
						Placeholder: "Default", Masked: true}}
				}},
			}},
		core.Text{Content: "pee2pee " + core.App().Version + " · Built on croc by Zack Scholl\nPlease wash your hands.", Selectable: core.SelectableOn,
			Style: ui.TypeCaption.Merge(core.Style{TextAlign: core.TextAlignCenter, Color: core.ColorTextMuted})},
	}}
}
