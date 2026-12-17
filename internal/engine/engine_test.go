package engine

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestWorkflow(t *testing.T) {
	dir := t.TempDir()
	b := Binding{Folder: t.TempDir(), Report: filepath.Join(dir, "report.xlsx"), Script: "return files.map(f => ({name:f.name, bytes:f.size * (args.factor || 1)}))"}
	if err := os.WriteFile(filepath.Join(b.Folder, "sample.txt"), []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if _, err := b.Call(ctx, "report.run", false, nil); err == nil {
		t.Fatal("query could write")
	}
	r, err := b.Call(ctx, "report.preview", false, Row{"factor": 2})
	if err != nil {
		t.Fatal(err)
	}
	if r.Data["rows"].([]any)[0].(Row)["bytes"] != float64(6) {
		t.Fatal(r)
	}
	if _, err = os.Stat(b.Report); !os.IsNotExist(err) {
		t.Fatal("preview wrote file")
	}
	r, err = b.Call(ctx, "report.run", true, nil)
	if err != nil {
		t.Fatal(err)
	}
	b.Revision = r.Revision
	next, err := b.Watch(ctx, r.Fingerprint)
	if err != nil || next.Data != nil {
		t.Fatal(next, err)
	}
	if err = os.Remove(filepath.Join(b.Folder, "sample.txt")); err != nil {
		t.Fatal(err)
	}
	next, err = b.Watch(ctx, r.Fingerprint)
	if err != nil || next.Revision == "" {
		t.Fatal(next, err)
	}
	rows, headers, err := readWorkbook(ctx, b.Report)
	if err != nil || len(rows) != 0 || !slices.Equal(headers, []string{"bytes", "name"}) {
		t.Fatal("empty report lost its columns", rows, headers, err)
	}
}

func TestScriptLimits(t *testing.T) {
	for _, body := range []string{"return 5", "return [{value:{}}]", "throw Error('bad')", "while(true){}"} {
		ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
		_, err := transform(ctx, body, Row{})
		cancel()
		if err == nil {
			t.Fatal(body)
		}
	}
}

func TestNoFeedbackLoop(t *testing.T) {
	dir := t.TempDir()
	b := Binding{Report: filepath.Join(dir, "report.xlsx"), Folder: dir, Script: "return files"}
	if _, err := b.Watch(t.Context(), ""); err == nil {
		t.Fatal("watching the output directory")
	}
	b.Folder = ""
	b.Workbook = b.Report
	if _, err := b.Watch(t.Context(), ""); err == nil {
		t.Fatal("watching the output workbook")
	}
}
