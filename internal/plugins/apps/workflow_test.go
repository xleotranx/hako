package apps

import (
	"github.com/xleotranx/hako/internal/store"
	"os"
	"path/filepath"
	"testing"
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
