package main

import (
	_ "embed"

	"github.com/nsgo-dev/nsgo/core"
)

//go:embed assets/logo.png
var logo []byte

// appTheme is NSGo's own with the logo's yellow for its accent. Text on the
// yellow is dark, as white on it cannot be read.
func appTheme() *core.Theme {
	t := core.DefaultTheme()
	ink := core.RGB(0x2b2200)

	light := &t.Light
	light.Accent, light.AccentHover, light.AccentPressed = core.RGB(0xe8bc01), core.RGB(0xdbb000), core.RGB(0xc79f00)
	light.AccentText = ink
	light.Selection, light.Focus = core.RGBA(0xe8bc01, 0.35), core.RGB(0x8a6d00)
	light.SetColor("accentFill", light.Accent)

	dark := &t.Dark
	dark.Accent, dark.AccentHover, dark.AccentPressed = core.RGB(0xffd21f), core.RGB(0xffdb4d), core.RGB(0xe8bc01)
	dark.AccentText = ink
	dark.Selection, dark.Focus = core.RGBA(0xffd21f, 0.30), core.RGB(0xffd21f)
	dark.SetColor("accentFill", dark.Accent)
	return t
}
