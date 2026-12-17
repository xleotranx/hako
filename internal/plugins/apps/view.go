package apps

import (
	"fmt"
	"strings"
	"time"

	"github.com/xleotranx/hako/llm"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/xleotranx/wada-kit/contract/settings"
	"github.com/xleotranx/wada-kit/native"
)

// ideas fill the box for someone who doesn't know what to ask for.
var ideas = []struct{ label, ask string }{
	{"Habit tracker", "A habit tracker. I add habits, tick each one off for today, and see my streaks."},
	{"Split a bill", "Split a restaurant bill between friends, with a tip."},
	{"Client list", "A list of clients with name, company, email and status. I can search, filter by status, add, edit and delete."},
	{"File report", "Create an inbox and watch it. Automatically generate an Excel report of file names, sizes and types. Show totals and a chart by extension."},
}

// titleBar goes to the settings and back.
func (p *Plugin) titleBar(c *ui.Context) {
	label, page := "Settings", settings.PageID
	if p.host.Page() == settings.PageID {
		label, page = "Done", pageID
	}
	native.Button(c.Key("apps-settings"), label, native.ButtonGhost).Height(26).Padding(0, 10).OnClick(func() { p.host.ShowPage(page) })
}

func (p *Plugin) page(c *ui.Context) {
	pal := native.PaletteFor(c)
	ui.Row(c).Fill().MinHeight(0).Children(func() {
		p.sidebar(c, pal)
		ui.Column(c).Width(0).Grow(1).FillHeight().Children(func() {
			if p.open != nil {
				p.appView(c.Key("app:"+p.open.ID), pal, p.open)
			} else {
				p.newView(c.Key("new"), pal)
			}
		})
	})
	p.confirmDelete(c)
}

func (p *Plugin) sidebar(c *ui.Context, pal native.Palette) {
	ui.Column(c).Width(220).FillHeight().Shrink(0).Padding(12).Gap(8).BorderColor(pal.Hairline).BorderWidth(0, 1, 0, 0).Children(func() {
		p.sideRow(c.Key("new-app"), pal, "New app", p.open == nil, p.startNew, func() {
			ui.Icon(c, iconPlus()).Width(16).Height(16).TextColor(pal.Orange)
		})
		ui.Scroll(c.Key("apps")).FillWidth().Height(0).Grow(1).Children(func() {
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				for _, a := range p.apps {
					p.sideRow(c.Key(a.ID), pal, a.Title, p.open == a, func() { p.show(a) }, func() {
						if a.busy() {
							ui.Spinner(c).Width(14).Height(14)
						}
					})
				}
			})
		})
	})
}

func (p *Plugin) sideRow(c *ui.Context, pal native.Palette, title string, chosen bool, on func(), mark func()) {
	row := ui.ButtonBase(c).Label(title).FillWidth().MinHeight(34).Padding(7, 10).Radius(8).Cursor(ui.CursorPointer)
	if chosen {
		row.Background(pal.Selected)
	} else if row.Hovered() {
		row.Background(pal.Hover)
	}
	row.OnClick(on)
	row.Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			mark()
			ui.Text(c, title).FontSize(13).FontWeight(500).TextColor(pal.Text).Width(0).Grow(1).SingleLine()
		})
	})
}

func (p *Plugin) newView(c *ui.Context, pal native.Palette) {
	ui.Column(c).Fill().Center().Padding(24).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(640).Gap(18).Children(func() {
			ui.Column(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "What app do you need?").FontSize(26).FontWeight(600).TextColor(pal.Text)
				ui.Text(c, "Describe the app, its data and when it should run. Include a folder or Excel path if needed.").FontSize(14).TextColor(pal.Muted)
			})
			ui.Column(c).FillWidth().Padding(14, 16).Gap(10).Radius(15).Background(pal.Raised).Border(1, pal.Hairline).Children(func() {
				box := ui.TextAreaBase(c.Key("draft"), &p.draft).Label("New app").FillWidth().Height(96).FontSize(16).TextColor(pal.Text).
					Placeholder("Watch ~/Downloads and update an Excel report whenever files change")
				if p.focus {
					box.Focus()
					p.focus = false
				}
				ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
					native.Button(c.Key("report"), "New Excel report", native.ButtonSecondary).Height(32).OnClick(p.newReport)
					native.Button(c.Key("inventory"), "Excel inventory", native.ButtonGhost).Height(32).OnClick(p.newInventory)
					ui.Spacer(c)
					native.Button(c.Key("build"), "Build app", native.ButtonPrimary).Tooltip("Build app ⌘↵").Height(32).
						Disabled(strings.TrimSpace(p.draft) == "" || p.needsKey()).OnClick(p.buildApp)
				})
			})
			if p.needsKey() {
				ui.Row(c).FillWidth().Gap(12).Padding(10, 14).Radius(10).Border(1, pal.Hairline).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "Hako needs an API key for the AI model before it can build.").FontSize(13).TextColor(pal.Text).Width(0).Grow(1)
					native.Button(c.Key("add-key"), "Open Settings", native.ButtonSecondary).Height(28).OnClick(func() { p.host.ShowPage(settings.PageID) })
				})
				return
			}
			ui.Row(c).FillWidth().Gap(6).Wrap().Justify(ui.Center).Children(func() {
				for _, idea := range ideas {
					native.Button(c.Key("idea:"+idea.label), idea.label, native.ButtonSecondary).Height(28).Padding(0, 12).
						OnClick(func() { p.draft, p.focus = idea.ask, true })
				}
			})
		})
	})
}

func (p *Plugin) appView(c *ui.Context, pal native.Palette, a *app) {
	if a.editor != nil {
		p.workflowView(c, pal, a)
		return
	}
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).FillWidth().Height(40).Shrink(0).Padding(0, 14).Gap(6).AlignItems(ui.Center).BorderColor(pal.Hairline).BorderWidth(0, 0, 1, 0).Children(func() {
			if !a.busy() && a.Source != "" {
				native.Button(c.Key("data"), "Data & automation", native.ButtonGhost).Height(28).OnClick(a.edit)
				if w := a.Workflow; w != nil {
					if a.exec.writing {
						ui.Spinner(c).Width(14).Height(14)
					} else if w.Trigger != "" {
						ui.Text(c, w.Trigger).FontSize(12).TextColor(pal.Muted)
					}
					openLabel := "Open report"
					if w.Trigger == "Excel" {
						openLabel = "Open workbook"
						native.Button(c.Key("reload"), "Reload", native.ButtonSecondary).Height(28).Disabled(a.exec.active != 0).OnClick(func() { p.reloadExcel(a) })
					} else {
						native.Button(c.Key("run"), "Run now", native.ButtonSecondary).Height(28).Disabled(a.exec.writing).OnClick(func() { p.runReport(a, "Manual") })
					}
					if w.Folder != "" && w.Folder == p.inbox(a) {
						native.Button(c.Key("inbox"), "Open inbox", native.ButtonGhost).Height(28).OnClick(func() {
							if err := mygo.Shell.OpenPath(w.Folder); err != nil {
								p.tell("Couldn’t open inbox", err)
							}
						})
					}
					if w.Revision != "" {
						native.Button(c.Key("xlsx"), openLabel, native.ButtonGhost).Height(28).OnClick(func() {
							if err := mygo.Shell.OpenPath(p.binding(a, w).Report); err != nil {
								p.tell("Couldn't open report", err)
							}
						})
					}
				}
			}
			if a.busy() && !a.run.Empty() {
				ui.Spinner(c).Width(14).Height(14)
				ui.Text(c, stage(a)).FontSize(12).TextColor(pal.Muted)
			}
			ui.Spacer(c)
			if a.busy() {
				native.Button(c.Key("stop"), "Stop", native.ButtonSecondary).Height(28).Padding(0, 12).OnClick(func() { p.stop(a) })
			}
			if a.undo != "" && !a.busy() && !a.exec.writing {
				native.Button(c.Key("undo"), "Undo change", native.ButtonGhost).Height(28).Padding(0, 8).OnClick(func() { p.undo(a) })
			}
			if a.Source != "" {
				b := native.Button(c.Key("delete"), "", native.ButtonGhost).Label("Delete app").Tooltip("Delete app").Width(28).Height(28).Padding(0).Center()
				b.Children(func() { ui.Icon(c, iconTrash()).Width(15).Height(15).TextColor(pal.Muted) })
				b.OnClick(func() { p.deleting = a })
			}
		})
		if a.exec.syncError != "" {
			ui.Text(c, "Excel sync paused. "+a.exec.syncError).FillWidth().Padding(10, 20).FontSize(13).TextColor(pal.Danger)
		}
		if a.err != "" {
			ui.Row(c).FillWidth().Shrink(0).Padding(10, 20).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.err).FontSize(13).TextColor(pal.Danger).Width(0).Grow(1)
				if a.retry != nil {
					native.Button(c.Key("retry"), "Try again", native.ButtonSecondary).Height(28).OnClick(a.retry)
				}
			})
		}
		ui.Column(c).FillWidth().Height(0).Grow(1).Children(func() {
			switch {
			case !a.run.Empty():
				ui.Row(c).Fill().Justify(ui.Center).Children(func() { // not wider than is easy to read
					ui.Column(c).Width(0).Grow(1).MaxWidth(920).FillHeight().Children(func() { a.run.View(c.Key("page"), nil) })
				})
			case a.busy():
				waitView(c, pal, a)
			}
		})
		p.changeView(c, pal, a)
	})
}

func stage(a *app) string {
	switch {
	case a.checking:
		return "Checking that it works…"
	case a.Source != "":
		return "Changing your app…"
	default:
		return "Building your app…"
	}
}

// waitView stands for the app until its first lines come.
func waitView(c *ui.Context, pal native.Palette, a *app) {
	c.After(time.Second)
	ui.Column(c).Fill().Center().Padding(32).Gap(10).Children(func() {
		ui.Spinner(c)
		ui.Text(c, fmt.Sprintf("%s %d s", stage(a), int(time.Since(a.since).Seconds()))).FontSize(14).FontWeight(600).TextColor(pal.Text)
		ui.Text(c, clip(strings.Join(strings.Fields(a.Request), " "), 90)).FontSize(12.5).TextColor(pal.Muted).SingleLine()
	})
}

func (p *Plugin) changeView(c *ui.Context, pal native.Palette, a *app) {
	if a.Source == "" {
		return // not before there is something to change
	}
	ui.Row(c).FillWidth().Shrink(0).BorderColor(pal.Hairline).BorderWidth(1, 0, 0, 0).Padding(10, 14, 10, 20).Gap(12).AlignItems(ui.Center).Children(func() {
		send := func() { p.changeApp(a, a.change) }
		ui.TextInputBase(c.Key("change"), &a.change).Label("Change this app").Width(0).Grow(1).Height(34).FontSize(15).TextColor(pal.Text).
			Placeholder("Change this app…").OnSubmit(send)
		b := native.Button(c.Key("send"), "", native.ButtonPrimary).Label("Send").Tooltip("Send").Radius(17).Padding(0).Width(34).Height(34).Center().Shrink(0).
			Disabled(a.busy() || a.exec.writing || strings.TrimSpace(a.change) == "")
		b.Children(func() { ui.Icon(c, iconSend()).Width(15).Height(15).TextColor(pal.Bg) })
		b.OnClick(send)
	})
}

// confirmDelete asks first, as the user's data goes with the app.
func (p *Plugin) confirmDelete(c *ui.Context) {
	a := p.deleting
	if a == nil {
		return
	}
	open := true
	chosen := ui.AlertDialogWith(c.Key("confirm-delete"), &open, "Delete "+a.Title+"?", "What you entered in it goes too. This can't be undone.",
		ui.AlertButton{Label: "Cancel"}, ui.AlertButton{Label: "Delete", Destructive: true})
	if chosen == 1 {
		p.deleteApp(a)
	}
	if chosen >= 0 || !open {
		p.deleting = nil
	}
}

func (p *Plugin) settings(c *ui.Context) {
	pal := native.PaletteFor(c)
	field := func(label, hint string, build func()) {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, label).FontSize(14).FontWeight(500).TextColor(pal.Text)
			build()
			if hint != "" {
				ui.Text(c, hint).FontSize(12.5).TextColor(pal.Muted)
			}
		})
	}
	hint := "It is kept in your Mac's Keychain."
	if p.keyFromEnv != "" && p.providerKey() != "" {
		hint = "Hako is using the key in " + p.keyFromEnv + "."
	}
	field("API key", hint, func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			native.TextBox(c.Key("key"), &p.keyDraft, native.TextBoxOptions{}).Label("API key").Password().Width(0).Grow(1).Placeholder("sk-…").OnSubmit(p.saveKey)
			native.Button(c.Key("save-key"), "Save", native.ButtonSecondary).OnClick(p.saveKey)
		})
	})
	text := func(key, label, hint, empty string, draft *string, set func(string) error) {
		field(label, hint, func() {
			native.TextBox(c.Key(key), draft, native.TextBoxOptions{}).Label(label).FillWidth().Placeholder(empty).OnChange(func() {
				p.tested = ""
				if err := set(strings.TrimSpace(*draft)); err != nil {
					p.tell("Couldn't save the setting", err)
				}
			})
		})
	}
	text("url", "Provider address", "Any provider with an OpenAI-compatible API works, also one on this Mac.", llm.DefaultBaseURL, &p.urlDraft, p.baseURL.Set)
	text("model", "Model", "", llm.DefaultModel, &p.modelDraft, p.model.Set)
	ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
		label := "Test"
		if p.testing {
			label = "Testing…"
		}
		native.Button(c.Key("test"), label, native.ButtonSecondary).Disabled(p.testing).OnClick(p.testModel)
		if p.tested != "" {
			color := pal.GreenBadge
			if p.testFailed {
				color = pal.Danger
			}
			ui.Text(c, p.tested).FontSize(13).TextColor(color).Width(0).Grow(1)
		}
	})
}
