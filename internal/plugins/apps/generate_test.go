package apps

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xleotranx/hako/internal/engine"
)

const generatedView = `root = App("File index", [stats, table, Button("Scan now", @Run(scan))])
data = Query("report.list", {}, {rows: []})
scan = Mutation("report.run", {})
stats = Metric("Files", @Count(data.rows))
table = Table([Col("File", data.rows.name), Col("Bytes", data.rows.bytes)], "Drop files into the folder.")`

const fileApp = generatedView + `
---workflow---
{"folder":"input","workbook":false,"trigger":"Manual"}
return files.map(f => ({name: f.name, bytes: f.size}))`

func TestOnePrompt(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(t.TempDir(), "Client files")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "private.txt"), []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	r := start(t, dir)
	r.answer.Store(fileApp)
	r.build("Build an Excel file index of \"" + folder + "\" with a button to scan again.")
	a := r.open
	if a.Workflow == nil || a.Workflow.Revision == "" || a.Workflow.Folder != folder || strings.Contains(a.Source, divider) {
		t.Fatal(a.Workflow, a.err, a.Source)
	}
	if !r.tt.HasText("private.txt") {
		t.Fatal(r.tt.Texts())
	}
	if body := r.asked.Load().(string); strings.Contains(body, "private.txt") || !strings.Contains(body, divider) {
		t.Fatal("incorrect request")
	}
	r.press("Scan now")
	r.h.Flush()
	if len(a.Workflow.History) != 2 {
		t.Fatal(a.Workflow.History)
	}
	old := a.Workflow.Script
	r.answer.Store(strings.Replace(fileApp, "bytes: f.size", "bytes: f.size*2", 1))
	r.changeApp(a, "Double the bytes")
	r.h.Flush()
	if a.Workflow.Script == old || a.err != "" {
		t.Fatal(a.err, a.Workflow)
	}
	r.undo(a)
	r.h.Flush()
	if a.Workflow.Script != old {
		t.Fatal("didn't restore the script")
	}
	again := start(t, dir)
	again.h.Flush()
	again.tt.Frame()
	if again.open.Workflow.Folder != folder || !again.tt.HasText("private.txt") {
		t.Fatal(again.tt.Texts())
	}
}

func TestGeneratedWatch(t *testing.T) {
	r := start(t, t.TempDir())
	r.answer.Store(strings.NewReplacer(`"input"`, `"inbox"`, `"Manual"`, `"Watch"`).Replace(fileApp))
	r.draft = "Watch a new inbox and write an Excel report"
	r.buildApp()
	// Stop the real timer before draining the deterministic worker queue.
	for r.open.busy() {
		if r.h.Work() > 0 {
			r.h.RunWork(0)
		}
		r.h.RunPosts()
	}
	a := r.open
	if a.exec.timer == nil || a.Workflow.Folder != r.inbox(a) {
		t.Fatal(a.err, a.Workflow)
	}
	a.exec.timer.Dispose()
	r.h.Flush()
	if err := os.WriteFile(filepath.Join(a.Workflow.Folder, "new.csv"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	r.tick(a)
	r.h.Flush()
	rows, err := engine.Workbook(t.Context(), r.binding(a, a.Workflow).Report)
	if err != nil || len(rows) != 1 || rows[0]["name"] != "new.csv" {
		t.Fatal(rows, err, a.Workflow)
	}
}

func TestRejectUnsafeGeneration(t *testing.T) {
	for _, bad := range []string{
		strings.Replace(fileApp, `"input"`, `"/tmp"`, 1),
		strings.Replace(fileApp, `"Manual"`, `"Daily"`, 1),
		strings.Replace(fileApp, `"input"`, `"none","path":"/tmp"`, 1),
		strings.Replace(fileApp, "report.list", "report.run", 1),
		strings.Replace(fileApp, "return files", "return BROKEN", 1),
		generatedView,
	} {
		g := generation{folder: t.TempDir()}
		if _, handled, err := g.compile(t.Context(), bad); !handled || err == nil || g.next != nil {
			t.Fatal(bad, err)
		}
	}
}
