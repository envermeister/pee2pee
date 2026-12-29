package main

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

// installMenu gives macOS its menu bar. Windows and Linux windows have none.
func (a *app) installMenu() {
	if a.cx.Env().OS() != core.OSMacOS || !desktop.IsAvailable(a.cx) {
		return
	}
	show := func(d direction) func() {
		return func() {
			a.page.Set(pageHome)
			if !a.running.GetUntracked() {
				a.outcome.Set(nil)
				a.direction.Set(d)
			}
		}
	}
	desktop.SetApplicationMenu(a.cx, []desktop.MenuItem{
		{Label: "pee2pee", Items: []desktop.MenuItem{
			{Role: desktop.MenuAbout}, {Separator: true},
			{Label: "Settings…", Shortcut: "mod+,", OnSelect: func() { a.page.Set(pageSettings) }}, {Separator: true},
			{Role: desktop.MenuHide}, {Role: desktop.MenuHideOthers}, {Role: desktop.MenuShowAll}, {Separator: true},
			{Role: desktop.MenuQuit},
		}},
		{Label: "Edit", Items: []desktop.MenuItem{
			{Role: desktop.MenuUndo}, {Role: desktop.MenuRedo}, {Separator: true},
			{Role: desktop.MenuCut}, {Role: desktop.MenuCopy}, {Role: desktop.MenuPaste}, {Role: desktop.MenuSelectAll},
		}},
		{Label: "View", Items: []desktop.MenuItem{
			{Label: "Send", Shortcut: "mod+1", OnSelect: show(sending)},
			{Label: "Receive", Shortcut: "mod+2", OnSelect: show(receiving)},
			{Label: "History", Shortcut: "mod+3", OnSelect: func() { a.page.Set(pageHistory) }},
		}},
		{Label: "Window", Items: []desktop.MenuItem{
			{Role: desktop.MenuMinimize}, {Role: desktop.MenuZoom}, {Separator: true}, {Role: desktop.MenuClose},
		}},
	})
}
