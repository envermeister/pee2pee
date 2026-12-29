package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

func (a *app) canSend() bool {
	if a.running.Get() || a.copying.Get() {
		return false
	}
	if a.asText.Get() {
		return strings.TrimSpace(a.message.Get()) != ""
	}
	return len(a.items.Get()) > 0
}

func (a *app) sendView(cx *core.Scope) core.Node {
	shortcut := "mod+enter"
	if a.phone() {
		shortcut = ""
	}
	return core.View{Style: ui.FillRest, Children: []core.Node{
		scroll(
			ui.Tabs[bool]{Variant: ui.TabsUnderline, Value: a.asText.Get, OnChange: a.asText.Set, Label: "What to send", TestID: "kind",
				Options: []ui.Option[bool]{
					{Value: false, Label: "Files", TestID: "kind-files"},
					{Value: true, Label: "Text", TestID: "kind-text"},
				}},
			core.Show{When: a.asText.Get, Then: a.messageField, Else: a.fileList},
		),
		core.View{Style: core.Style{Width: core.Pct(100), MaxWidth: core.Pt(560), AlignSelf: core.AlignCenter, Gap: 8, FlexShrink: core.NoShrink,
			Padding: core.Edges{Top: 8, Right: 16, Bottom: 16, Left: 16}}, Children: []core.Node{
			a.nearbyTargetBanner(),
			a.nearbyButton(),
			a.modeNote(),
			ui.Button{Text: "Send", Size: ui.SizeLarge, Shortcut: shortcut, Disabled: func() bool { return !a.canSend() },
				OnPress: a.startSend, TestID: "send", Style: core.Style{Width: core.Pct(100)}},
		}},
	}}
}

func (a *app) messageField(cx *core.Scope) core.Node {
	return ui.Input{Value: a.message.Get, OnChange: a.message.Set, Multiline: true, AutoFocus: true, NoAutoCorrect: true,
		Placeholder: "Write or paste a message or a link", Label: "Message", TestID: "message",
		Style: core.Style{MinHeight: core.Pt(200), MaxHeight: core.Pt(360), CaretColor: core.ColorText}}
}

func (a *app) fileList(cx *core.Scope) core.Node {
	hint := "Drop files or folders here"
	choices := []core.Node{
		ui.Button{Text: "Choose files", Variant: ui.ButtonSecondary, OnPress: a.pickFiles, TestID: "pick-files"},
		ui.Button{Text: "Choose folder", Variant: ui.ButtonSecondary, OnPress: a.pickFolder, TestID: "pick-folder"},
	}
	if a.phone() {
		hint = "Choose what to send"
		choices = []core.Node{
			ui.Button{Text: "Photos", Icon: lucide.Image, Variant: ui.ButtonSecondary, OnPress: a.pickPhotos, TestID: "pick-photos"},
			ui.Button{Text: "Files", Icon: lucide.File, Variant: ui.ButtonSecondary, OnPress: a.pickFiles, TestID: "pick-files"},
			ui.Button{Text: "Folder", Icon: lucide.Folder, Variant: ui.ButtonSecondary, OnPress: a.pickFolder, TestID: "pick-folder"},
		}
	}
	buttons := core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 8}, Children: choices}
	hintText := func() string {
		if a.copying.Get() {
			return "Copying the folder…"
		}
		return hint
	}
	return core.Show{When: func() bool { return len(a.items.Get()) == 0 },
		Then: func(*core.Scope) core.Node {
			return core.View{TestID: "drop-zone",
				Style: core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Gap: 12, MinHeight: core.Pt(260), Padding: core.All(24),
					BorderWidth: 1, BorderStyle: core.BorderDashed, BorderColor: ui.ColorFieldBorder, CornerRadius: ui.RadiusCard},
				Children: []core.Node{
					core.View{Style: core.Style{CornerRadius: 16, Overflow: core.Hidden}, Children: []core.Node{
						core.Image{Source: core.ImageSource{Data: logo}, Style: core.Style{Width: core.Pt(72), Height: core.Pt(72)}},
					}},
					core.Text{Content: "Gotta go?", Role: core.RoleHeader, Style: ui.TypeHeading},
					core.Text{ContentFunc: hintText, Style: ui.TypeBody.Merge(core.Style{Color: core.ColorTextMuted})},
					buttons,
				}}
		},
		Else: func(*core.Scope) core.Node {
			return core.View{Style: core.Style{Gap: 12}, Children: []core.Node{
				core.Dynamic(func(*core.Scope) core.Node {
					var rows []core.Node
					for _, it := range a.items.Get() {
						rows = append(rows, a.itemRow(it))
					}
					return ui.FormSection{Children: rows, TestID: "items"}
				}),
				buttons,
			}}
		}}
}

func (a *app) itemRow(it item) core.Node {
	icon, detail := lucide.File, formatBytes(it.Size)
	if it.Folder {
		icon, detail = lucide.Folder, "Folder"
	}
	return ui.FormRow{Leading: glyph(icon, 18, core.ColorTextMuted), Title: it.Name, TitleMaxLines: 1, Detail: detail,
		Control: ui.IconButton{Icon: lucide.X, Label: "Remove " + it.Name, OnPress: func() {
			discard([]item{it})
			a.items.Update(func(items []item) []item {
				return slices.DeleteFunc(slices.Clone(items), func(other item) bool { return other.Path == it.Path })
			})
		}}}
}

func (a *app) pickFiles() {
	a.cx.PickFiles(core.PickFilesOptions{Multiple: true, Title: "Choose files to send", Button: "Choose"}, func(files []core.File, err error) {
		if err != nil {
			a.toastError("The files could not be opened", err)
			return
		}
		a.addFiles(files)
	})
}

func (a *app) addFiles(files []core.File) {
	for _, f := range files {
		a.add([]string{f.Path}, f.Temporary)
	}
}

func (a *app) pickFolder() {
	a.cx.PickDirectories(core.PickDirectoriesOptions{Multiple: true, Title: "Choose folders to send", Button: "Choose"}, func(dirs []core.Directory, err error) {
		if err != nil {
			a.toastError("The folder could not be opened", err)
			return
		}
		var paths []string
		var elsewhere []core.Directory
		for _, d := range dirs {
			if d.Path == "" {
				elsewhere = append(elsewhere, d)
				continue
			}
			paths = append(paths, d.Path)
		}
		a.add(paths, false)
		if len(elsewhere) > 0 {
			a.copyFolders(elsewhere)
		}
	})
}

// drop adds what was dropped anywhere on the window.
func (a *app) drop(urls []string) {
	if a.running.GetUntracked() {
		a.toast("One stream at a time. Finish or cancel this one first.")
		return
	}
	var paths []string
	for _, u := range urls {
		if d, err := core.DirectoryFromURL(u); err == nil {
			paths = append(paths, d.Path)
		} else if f, err := core.FileFromURL(u); err == nil {
			paths = append(paths, f.Path)
		}
	}
	a.cx.Batch(func() {
		a.page.Set(pageHome)
		a.outcome.Set(nil)
		a.direction.Set(sending)
		a.asText.Set(false)
		a.add(paths, false)
	})
}

func (a *app) add(paths []string, temporary bool) {
	items := slices.Clone(a.items.GetUntracked())
	failed := 0
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil || !filepath.IsAbs(p) {
			failed++
			continue
		}
		if slices.ContainsFunc(items, func(it item) bool { return it.Path == p }) {
			continue
		}
		items = append(items, item{Path: p, Name: filepath.Base(p), Size: info.Size(), Folder: info.IsDir(), Temporary: temporary})
	}
	a.items.Set(items)
	if failed > 0 {
		a.toast(plural(failed, "item", "items") + " could not be read")
	}
}
