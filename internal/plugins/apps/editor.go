package apps

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/xleotranx/hako/internal/store"
	"github.com/xleotranx/hako/llm"
	"github.com/xleotranx/wada-kit/kernel"
	"github.com/xleotranx/wada-kit/native"
)

const reportView = `root = App("Excel report", [metrics, actions, table], "Choose inputs and edit the script in Data & automation.")
files = Query("folder.list", {}, {rows: []})
sheet = Query("sheet.list", {}, {rows: []})
saved = Query("report.list", {}, {rows: [], sample: []})
write = Mutation("report.run", {})
metrics = Grid([Metric("Files", @Count(files.rows)), Metric("Source rows", @Count(sheet.rows)), Metric("Report rows", @Count(saved.rows))], 3)
actions = Row([Button("Generate report", @Run(write), "primary"), Button("Refresh", @Action([@Run(files), @Run(sheet), @Run(saved)]))])
table = Table([Col("Saved report · first 50 rows", saved.sample)], "Generate a report to see the results here.")`

const defaultScript = `// Return one object per Excel row.
if (rows.length) return rows
return files.map(f => ({
  Name: f.name, Type: f.extension,
  Bytes: f.size, Modified: f.modified
}))`

type editor struct {
	draft            store.Workflow
	prompt, feedback string
	failed           bool
	task             kernel.Task
}

func (p *Plugin) newReport() {
	p.template("Excel report", "A local Excel report from a folder or workbook.", reportView, defaultScript)
	p.open.edit()
}

func (p *Plugin) template(title, request, source, script string) {
	p.leave()
	a := &app{App: store.App{ID: fmt.Sprintf("app-%d", time.Now().UnixNano()), Title: title, Request: request, Source: source, Workflow: &store.Workflow{Script: script}}}
	p.apps = append([]*app{a}, p.apps...)
	p.save(a)
	p.show(a)
}

func (a *app) edit() {
	d := store.Workflow{Script: defaultScript}
	if a.Workflow != nil {
		d = *a.Workflow
	}
	a.editor = &editor{draft: d}
}

func (p *Plugin) applyWorkflow(a *app) {
	w := a.editor.draft
	if a.Workflow != nil {
		w.History, w.Revision, w.Fingerprint = a.Workflow.History, a.Workflow.Revision, a.Workflow.Fingerprint
		if w.Script != a.Workflow.Script || w.Folder != a.Workflow.Folder || w.Workbook != a.Workflow.Workbook {
			w.Fingerprint = ""
		}
	}
	next := a.App
	next.Workflow = &w
	if err := p.store.Save(next); err != nil {
		p.tell("Couldn't save workflow", err)
		return
	}
	a.disposeRuns()
	a.Workflow = &w
	a.editor = nil
	p.arm(a)
	a.run.Refresh()
}

func (p *Plugin) pick(e *editor, folder bool) {
	opts := mygo.OpenDialogOptions{Directory: folder, Title: "Choose a folder to scan"}
	if !folder {
		opts.Title = "Choose an Excel workbook"
		opts.Filters = []mygo.FileFilter{{Name: "Excel", Extensions: []string{"xlsx"}}}
	}
	kernel.Go(p.ctx, &e.task, func(context.Context) ([]string, error) { return mygo.Dialog.Open(opts) }, func(paths []string, err error) {
		if err != nil {
			p.tell("Couldn't connect", err)
			return
		}
		if len(paths) > 0 {
			if folder {
				e.draft.Folder = paths[0]
			} else {
				e.draft.Workbook = paths[0]
			}
			e.feedback = ""
		}
	})
}

func (p *Plugin) preview(a *app, e *editor) {
	b := p.binding(a, &e.draft)
	e.feedback = ""
	kernel.Go(p.ctx, &e.task, func(ctx context.Context) (string, error) {
		r, err := b.Call(ctx, "report.preview", false, nil)
		if err != nil {
			return "", err
		}
		rows := r.Data["rows"].([]any)
		lines := []string{fmt.Sprintf("%d rows  ·  Preview only", len(rows))}
		for _, row := range rows[:min(4, len(rows))] {
			raw, _ := json.Marshal(row)
			lines = append(lines, clip(string(raw), 150))
		}
		return strings.Join(lines, "\n"), nil
	}, func(msg string, err error) {
		if b.Script != e.draft.Script {
			return
		}
		e.failed = err != nil
		e.feedback = msg
		if err != nil {
			e.feedback = clip(err.Error(), 300)
		}
	})
}

func (p *Plugin) draftScript(e *editor) {
	b := p.builder()
	original := e.draft.Script
	request := llm.Request{APIKey: b.APIKey, BaseURL: b.BaseURL, Model: b.Model, MaxTokens: 2000, Messages: []llm.Message{
		{Role: "system", Content: "Write only a synchronous JavaScript function body without fences. Inputs are files (array of {name,size in bytes,extension,modified ISO}), rows (Excel array of objects keyed by header with string values) previous (last saved Excel report rows as text), and args (object, normally empty). Return an array of flat objects with primitive cells for Excel. No APIs, imports, file contents or I/O. Never invent records."},
		{Role: "user", Content: e.prompt},
	}}
	if len(e.draft.Sheets) > 0 {
		schema, _ := json.Marshal(e.draft.Sheets)
		request.Messages[0].Content = "Write a synchronous JavaScript function body only. Inputs previous (an object of arrays of rows keyed by sheet name) and args. Preserve the existing action arguments and unaffected rows. Return an object with all sheets even if empty. No I/O. Schema: " + string(schema) + "\nCurrent script:\n" + original
	}
	e.feedback = ""
	kernel.Go(p.ctx, &e.task, func(ctx context.Context) (string, error) {
		text, _, err := b.Client.Stream(ctx, request, func(string) {})
		return strings.TrimSpace(text), err
	}, func(text string, err error) {
		e.failed = err != nil
		if err != nil {
			e.feedback = clip(err.Error(), 300)
			return
		}
		if strings.HasPrefix(text, "\x60\x60\x60") {
			_, text, _ = strings.Cut(text, "\n")
			text = strings.TrimSuffix(text, "\x60\x60\x60")
		}
		if e.draft.Script != original {
			e.feedback = "Script changed while drafting. Kept your edits."
			return
		}
		e.draft.Script = strings.TrimSpace(text)
		e.feedback = "Draft ready. Preview it before saving."
	})
}

func (p *Plugin) workflowView(c *ui.Context, pal native.Palette, a *app) {
	e := a.editor
	w := &e.draft
	busy := e.task.Running()
	ui.Row(c).FillWidth().Padding(10, 18).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "Data & automation").FontSize(17).FontWeight(600).TextColor(pal.Text)
		ui.Spacer(c)
		if busy || a.exec.writing {
			ui.Spinner(c).Width(14).Height(14)
		}
		native.Button(c.Key("cancel"), "Cancel", native.ButtonGhost).OnClick(func() { e.task.Cancel(); a.editor = nil })
		native.Button(c.Key("apply"), "Save changes", native.ButtonPrimary).Disabled(busy || a.exec.writing || strings.TrimSpace(w.Script) == "").OnClick(func() { p.applyWorkflow(a) })
	})
	ui.Scroll(c.Key("editor")).FillWidth().Height(0).Grow(1).Children(func() {
		ui.Column(c).FillWidth().Padding(18).Gap(12).Children(func() {
			heading := func(s string) { ui.Text(c, s).FontSize(14).FontWeight(600).TextColor(pal.Text) }
			note := func(s string) { ui.Text(c, s).FontSize(12.5).TextColor(pal.Muted).FillWidth() }
			if len(w.Sheets) > 0 {
				heading("Excel workbook")
				for _, name := range slices.Sorted(maps.Keys(w.Sheets)) {
					note(name + "  ·  " + strings.Join(w.Sheets[name], ", "))
				}
			} else if len(w.Columns) > 0 {
				heading("Excel database")
				note("Use Open workbook to edit plain values on the single sheet. Keep these columns in order: " + strings.Join(w.Columns, ", "))
			} else {
				heading("Read-only inputs")
				for _, item := range []struct {
					label  string
					path   *string
					folder bool
				}{{"Choose folder", &w.Folder, true}, {"Choose Excel file", &w.Workbook, false}} {
					ui.Row(c.Key(item.label)).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
						native.Button(c.Key(item.label+"pick"), item.label, native.ButtonSecondary).Disabled(busy).OnClick(func() { p.pick(e, item.folder) })
						if *item.path != "" {
							ui.Text(c, filepath.Base(*item.path)).TextColor(pal.Text).Width(0).Grow(1).SingleLine()
							native.Button(c.Key(item.label+"remove"), "Remove", native.ButtonGhost).Disabled(busy).OnClick(func() { *item.path = ""; e.feedback = "" })
						} else {
							ui.Text(c, "Optional").FontSize(13).TextColor(pal.Muted)
						}
					})
				}
			}
			heading("Report script")
			if len(w.Sheets) > 0 {
				note("JavaScript receives the saved sheets in previous and the action in args. Return every sheet as an array of records keyed by sheet name.")
			} else {
				note("JavaScript receives files (name, size, extension, modified), rows (first sheet), previous (saved report) and args. Excel values are text. Return an array of objects.")
			}
			if !p.needsKey() {
				ui.Row(c).FillWidth().Gap(8).Children(func() {
					ui.TextInputBase(c.Key("askscript"), &e.prompt).Label("Describe report").Placeholder("Describe a new script, e.g. total bytes by extension").Width(0).Grow(1).Height(30).TextColor(pal.Text)
					native.Button(c.Key("draftscript"), "Draft with AI", native.ButtonSecondary).Disabled(busy || strings.TrimSpace(e.prompt) == "").OnClick(func() { p.draftScript(e) })
				})
			}
			ui.Column(c).FillWidth().Padding(10).Background(pal.Raised).Border(1, pal.Hairline).Radius(8).Children(func() {
				ui.TextAreaBase(c.Key("script"), &w.Script).Label("JavaScript").FillWidth().Height(126).FontSize(13).TextColor(pal.Text).OnChange(func() { e.feedback = "" })
			})
			ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
				native.Button(c.Key("preview"), "Preview", native.ButtonSecondary).Disabled(busy).OnClick(func() { p.preview(a, e) })
				ui.Text(c, "Saved actions replace this app’s workbook.").FontSize(12).TextColor(pal.Muted)
			})
			if e.feedback != "" {
				color := pal.Text
				if e.failed {
					color = pal.Danger
				}
				ui.Text(c, e.feedback).FillWidth().FontSize(13).TextColor(color)
			}
			if w.Trigger == "Excel" {
				note("Hako checks for saved Excel edits every two seconds while open.")
			} else {
				heading("Run while Hako is open")
				ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
					modes := []string{"", "Watch", "Every minute", "Hourly"}
					if a.Workflow != nil && strings.HasPrefix(a.Workflow.Trigger, "Daily ") {
						modes = append(modes, a.Workflow.Trigger)
					}
					for _, mode := range modes {
						label := mode
						if mode == "" {
							label = "Manual"
						}
						style := native.ButtonSecondary
						if w.Trigger == mode {
							style = native.ButtonPrimary
						}
						native.Button(c.Key("mode"+label), label, style).OnClick(func() { w.Trigger = mode })
					}
				})
				note("Watch checks inputs every 5 seconds and runs when they change. Saved settings remain active until you apply changes.")
			}
			heading("Recent runs")
			if a.Workflow == nil || len(a.Workflow.History) == 0 {
				note("No runs yet.")
			} else {
				for _, line := range a.Workflow.History {
					note(line)
				}
			}
		})
	})
}
