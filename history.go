package main

import (
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/envermeister/pee2pee/internal/transfer"
)

const historyLimit = 100

func (a *app) remember(d direction, res transfer.Result) {
	if a.settings.GetUntracked().NoHistory {
		return
	}
	r := record{Time: time.Now(), Direction: d, Summary: summary(res)}
	// An iPhone moves the app's folder with every update.
	if d == receiving && res.Text == "" && !a.phone() {
		r.Path = res.Path
	}
	err := a.history.Update(func(records []record) []record {
		records = append([]record{r}, records...)
		return records[:min(len(records), historyLimit)]
	})
	if err != nil {
		a.toastError("The history could not be saved", err)
	}
}

func (a *app) historyPage(cx *core.Scope) core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		records := a.history.Get()
		if len(records) == 0 {
			text := "Nothing has flowed yet. Finished transfers show here, and only on this device."
			if a.settings.Get().NoHistory {
				text = "History is off. You can turn it on in settings."
			}
			return core.View{Style: core.Style{AlignItems: core.AlignCenter, Gap: 12, Padding: core.Symmetric(80, 24)}, Children: []core.Node{
				glyph(lucide.Droplets, 40, core.ColorAccent), note(text),
			}}
		}
		var rows []core.Node
		for _, r := range records {
			row := ui.FormRow{Leading: glyph(lucide.ArrowUp, 18, core.ColorTextMuted), Title: r.Summary, TitleMaxLines: 1,
				Detail: r.Time.Local().Format("2 Jan 2006, 15:04")}
			if r.Direction == receiving {
				row.Leading = glyph(lucide.ArrowDown, 18, core.ColorTextMuted)
			}
			if r.Path != "" {
				row.Control = ui.IconButton{Icon: lucide.FolderOpen, Label: revealLabel(cx), OnPress: func() { a.reveal(r.Path) }}
			}
			rows = append(rows, row)
		}
		return core.View{Style: core.Style{Gap: 12}, Children: []core.Node{
			ui.FormSection{Children: rows, TestID: "records"},
			ui.Button{Text: "Clear history", Variant: ui.ButtonSecondary, OnPress: a.history.Reset, TestID: "clear-history", Style: core.Style{AlignSelf: core.AlignStart}},
		}}
	})
}
