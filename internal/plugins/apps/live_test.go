package apps

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xleotranx/hako/internal/engine"
	"github.com/xleotranx/hako/llm"
	"github.com/xleotranx/wada-kit/kernel"
	"github.com/xleotranx/wada-kit/kernel/kerneltest"
	"github.com/xleotranx/wada-kit/kittest"
)

// TestLiveWatch uses a real model only when explicitly enabled. Keep the
// generated app on disk so the native shell can reopen it with its real timer.
func TestLiveWatch(t *testing.T) {
	parent := os.Getenv("HAKO_LIVE_WATCH")
	if parent == "" {
		t.Skip("set HAKO_LIVE_WATCH to a temporary output directory")
	}
	dir, err := os.MkdirTemp(parent, "run-")
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(dir, "Incoming files")
	if err = os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(folder, "alpha.txt"), []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	r, wait := liveRig(t, dir)
	r.draft = fmt.Sprintf(`Watch the folder "%s" and automatically update an Excel report whenever files are added, modified or removed. Keep one row per current file, with columns name, bytes, extension and modified. Show a table of the files, a file count, total bytes and a Rescan button.`, folder)
	r.press("Build app")
	wait(2*time.Minute, func() bool { return !r.open.busy() })
	a := r.open
	if a.exec.timer == nil || a.Workflow == nil || a.Workflow.Trigger != "Watch" || a.Workflow.Folder != folder {
		t.Fatal("no active folder watch:", strings.ReplaceAll(a.err, r.key, "[redacted]"))
	}
	report := r.binding(a, a.Workflow).Report
	check := func(runs int, want map[string]string) {
		t.Helper()
		wait(12*time.Second, func() bool { return len(a.Workflow.History) >= runs && a.exec.active == 0 })
		r.tt.Frame()
		if problems := a.run.Problems(); len(problems) > 0 {
			t.Fatal(problems)
		}
		rows, err := engine.Workbook(t.Context(), report)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, row := range rows {
			name, _ := row["name"].(string)
			got[name], _ = row["bytes"].(string)
			if row["extension"] != strings.TrimPrefix(filepath.Ext(name), ".") || fmt.Sprint(row["modified"]) == "" || row["modified"] == nil {
				t.Fatal(row)
			}
			if !r.tt.HasText(name) {
				t.Fatal("file missing from view", name, r.tt.Texts())
			}
		}
		if len(rows) != len(want) || !maps.Equal(got, want) {
			t.Fatal(got, want, a.Workflow.History)
		}
		t.Log(a.Title, a.Workflow.History[0], got)
	}
	check(1, map[string]string{"alpha.txt": "3"})
	second := filepath.Join(folder, "beta.csv")
	if err = os.WriteFile(second, []byte("id,qty\n1,7\n"), 0600); err != nil {
		t.Fatal(err)
	}
	check(2, map[string]string{"alpha.txt": "3", "beta.csv": "11"})
	shoot(t, r.tt, "live")
	if err = os.WriteFile(second, []byte("id,qty\n1,70\n"), 0600); err != nil {
		t.Fatal(err)
	}
	check(3, map[string]string{"alpha.txt": "3", "beta.csv": "12"})
	if err = os.Remove(filepath.Join(folder, "alpha.txt")); err != nil {
		t.Fatal(err)
	}
	check(4, map[string]string{"beta.csv": "12"})
	r.press("Rescan")
	check(5, map[string]string{"beta.csv": "12"})
}

func liveRig(t *testing.T, dir string) (*rig, func(time.Duration, func() bool)) {
	r := &rig{t: t, fake: &kittest.Host{Data: dir}}
	// Use the kernel's real background workers so the scheduler itself fires.
	posts := make(chan func(), 256)
	k := kernel.New(kernel.Options{Store: kerneltest.NewStore(), Strict: true, Post: func(fn func()) { posts <- fn }})
	if err := k.Install(r.fake.New, kerneltest.Keep(&r.Plugin, func() *Plugin { return New().(*Plugin) })); err != nil {
		t.Fatal(err)
	}
	if err := k.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := k.Close(ctx); err != nil {
			t.Error(err)
		}
	})
	wait := func(limit time.Duration, ready func() bool) {
		t.Helper()
		timer := time.NewTimer(limit)
		defer timer.Stop()
		for !ready() {
			select {
			case fn := <-posts:
				fn()
			case <-timer.C:
				t.Fatal("timed out waiting for the app")
			}
		}
	}
	if r.needsKey() {
		t.Fatal("missing OpenCode Go key")
	}
	if err := r.model.Set("deepseek-v4.1-flash"); err != nil {
		t.Fatal(err)
	}
	t.Log("Generating with", llm.DefaultBaseURL, r.model.Get(), "in", dir)
	r.tt = screen(r.Plugin, r.page, false)

	return r, wait
}
