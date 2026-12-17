package apps

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xleotranx/hako/internal/engine"
	"github.com/xleotranx/hako/internal/store"
	"github.com/xleotranx/hako/openui"
)

func TestBackgroundReport(t *testing.T) {
	r := start(t, t.TempDir())
	w := &store.Workflow{Folder: t.TempDir(), Script: "return files", Trigger: "Watch"}
	a := &app{App: store.App{ID: "test", Workflow: w, Source: counter}}
	r.apps = append(r.apps, a)
	r.tick(a)
	r.tick(a)
	r.h.Flush()
	if len(w.History) != 1 || w.Revision == "" {
		t.Fatal(w)
	}
	r.tick(a)
	r.h.Flush()
	if len(w.History) != 1 {
		t.Fatal("unchanged input ran twice")
	}
	if err := os.WriteFile(filepath.Join(w.Folder, "hello"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	r.tick(a)
	r.h.Flush()
	if len(w.History) != 2 {
		t.Fatal(w)
	}
	w.Script = "throw Error('stop')"
	r.tick(a)
	r.h.Flush()
	if w.Trigger != "" || len(w.History) != 3 {
		t.Fatal(w)
	}
	apps, err := r.store.List()
	if err != nil || len(apps) != 1 || apps[0].Workflow.Revision != w.Revision {
		t.Fatal(apps, err)
	}
}

func TestReportEditor(t *testing.T) {
	dir := t.TempDir()
	r := start(t, dir)
	r.press("New Excel report")
	r.h.Flush()
	a := r.open
	if problems := a.run.Problems(); len(problems) > 0 {
		t.Fatal(problems)
	}
	e := a.editor
	e.draft.Folder = t.TempDir()
	if err := os.WriteFile(filepath.Join(e.draft.Folder, "sample.pdf"), []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	shoot(t, r.tt, "editor")
	r.press("Preview")
	r.h.Flush()
	if e.failed || !strings.Contains(e.feedback, "sample.pdf") {
		t.Fatal(e.feedback)
	}
	r.press("Save changes")
	r.h.Flush()
	r.press("Generate report")
	r.h.Flush()
	r.tt.Frame()
	shoot(t, r.tt, "report")
	if a.Workflow.Revision == "" || len(a.Workflow.History) != 1 {
		t.Fatal(a.Workflow, r.tt.Texts())
	}
	rows, err := engine.Workbook(t.Context(), r.binding(a, a.Workflow).Report)
	if err != nil || len(rows) != 1 || rows[0]["Name"] != "sample.pdf" {
		t.Fatal(rows, err)
	}
	r.press("Data & automation")
	r.open.editor.draft.Script = "throw Error('oops')"
	r.press("Cancel", "Run now")
	r.h.Flush()
	if len(a.Workflow.History) != 2 || a.Workflow.Script != defaultScript {
		t.Fatal(a.Workflow)
	}
	again := start(t, dir)
	again.h.Flush()
	again.tt.Frame()
	if again.open.Workflow.Revision == "" || !strings.Contains(strings.Join(again.tt.Texts(), " "), "sample.pdf") {
		t.Fatal(again.tt.Texts())
	}
}

func TestInventory(t *testing.T) {
	r := start(t, t.TempDir())
	r.press("Excel inventory")
	r.h.Flush()
	a := r.open
	if problems := a.run.Problems(); len(problems) > 0 {
		t.Fatal(problems)
	}
	save := func(action string, qty int) {
		r.execute(a, openui.Fetch{Tool: "report.run", Mutation: true, Args: engine.Row{"action": action, "sku": "A1", "name": "Coffee", "quantity": qty}}, "Button", nil)
		r.h.Flush()
		r.tt.Frame()
	}
	save("save", 3)
	if !r.tt.HasText("Coffee") {
		t.Fatal(r.tt.Texts(), a.Workflow.History)
	}
	r.press("Edit")
	if a.run.State()["$sku"] != "A1" || a.run.State()["$qty"] != 3.0 {
		t.Fatal(a.run.State())
	}
	r.press("Save product")
	r.h.Flush()
	if len(a.Workflow.History) != 2 {
		t.Fatal(a.Workflow.History)
	}
	save("save", 8)
	rows, err := engine.Workbook(t.Context(), r.binding(a, a.Workflow).Report)
	if err != nil || len(rows) != 1 || rows[0]["quantity"] != "8" {
		t.Fatal(rows, err)
	}
	save("remove", 0)
	if r.tt.HasText("Coffee") {
		t.Fatal(r.tt.Texts(), a.Workflow.History)
	}
}

func TestScriptDraftIsLocalUntilSaved(t *testing.T) {
	r := start(t, t.TempDir())
	r.newReport()
	e := r.open.editor
	e.draft.Folder = t.TempDir()
	e.prompt = "count all files"
	r.answer.Store("return [{count: files.length}]")
	r.draftScript(e)
	r.h.Flush()
	if e.failed || e.draft.Script != r.answer.Load() || r.open.Workflow.Script != defaultScript {
		t.Fatal(e.feedback, e.draft.Script)
	}
	if body := r.asked.Load().(string); strings.Contains(body, e.draft.Folder) || !strings.Contains(body, e.prompt) {
		t.Fatal("unexpected model request")
	}
	r.preview(r.open, e)
	r.h.Flush()
	if e.failed || !strings.Contains(e.feedback, `"count":0`) {
		t.Fatal(e.feedback)
	}
}
