package apps

import (
	"encoding/json"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/xleotranx/hako/internal/store"

	"github.com/egoist/mygo/ui"
	"github.com/xleotranx/wada-kit/kernel/kerneltest"
	"github.com/xleotranx/wada-kit/kittest"
	"github.com/xleotranx/wada-kit/native"
)

const counter = `root = App("Counter", [Metric("Count", "" + $n), Button("Add one", @Set($n, $n + 1)), Button("Ask", @ToAssistant("Give me an idea"))])
$n = 0`

type rig struct {
	*Plugin
	t      *testing.T
	h      *kerneltest.Harness
	fake   *kittest.Host
	tt     *ui.Tester
	answer atomic.Value // the model's, or "" for an error
	asked  atomic.Value // the last request's body
}

// start runs the plugin on the apps in dir, with a model that says r.answer.
func start(t *testing.T, dir string) *rig {
	t.Helper()
	t.Setenv(keyEnv, "test-key")
	r := &rig{t: t, fake: &kittest.Host{Data: dir}}
	r.answer.Store(counter)
	r.asked.Store("")
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		raw, _ := io.ReadAll(req.Body)
		r.asked.Store(string(raw))
		answer := r.answer.Load().(string)
		if answer == "" {
			http.Error(w, "the model is out", http.StatusBadGateway)
			return
		}
		chunk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": answer}}}})
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: "+string(chunk)+"\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(s.Close)
	r.h = kerneltest.New(t, r.fake.New, kerneltest.Keep(&r.Plugin, func() *Plugin { return New().(*Plugin) }))
	if err := r.baseURL.Set(s.URL); err != nil {
		t.Fatal(err)
	}
	r.tt = screen(r.Plugin, r.page, false)
	return r
}

func screen(p *Plugin, view func(*ui.Context), dark bool) *ui.Tester {
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(native.Theme(dark))
		ui.Column(c).Fill().Background(native.PaletteFor(c).PanelBg).Children(func() { view(c) })
	}, 1040, 680)
	tt.Frame()
	return tt
}

func (r *rig) press(labels ...string) {
	r.t.Helper()
	for _, label := range labels {
		r.tt.Frame()
		if err := r.tt.Click(label); err != nil {
			r.t.Fatalf("%v, on screen: %q", err, r.tt.Texts())
		}
		r.tt.Frame()
	}
}

// build makes an app of request, and waits for it.
func (r *rig) build(request string) {
	r.t.Helper()
	r.startNew()
	r.draft = request
	r.press("Build app")
	r.h.Flush()
	r.tt.Frame()
}

// shoot saves the screen when HAKO_SHOTS names a folder.
func shoot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("HAKO_SHOTS")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestBuildUseAndChange(t *testing.T) {
	r := start(t, t.TempDir())
	shoot(t, r.tt, "new")
	r.build("count things")
	if len(r.apps) != 1 || r.open == nil || r.open.Title != "Counter" || r.open.busy() || r.open.err != "" {
		t.Fatalf("open = %+v", r.open)
	}
	if body := r.asked.Load().(string); !strings.Contains(body, "count things") || !strings.Contains(body, "OpenUI Lang") {
		t.Error("the model didn't get the request and the language")
	}
	r.press("Add one", "Add one")
	shoot(t, r.tt, "app")

	// A change is a patch of the program, and the count stays.
	r.answer.Store(`root = App("Tally", [Metric("Count", "" + $n), Button("Add one", @Set($n, $n + 1))])`)
	r.open.change = "rename it"
	r.press("Send")
	r.h.Flush()
	if a := r.open; a.Title != "Tally" || !strings.Contains(a.Source, "$n = 0") || a.run.State()["$n"] != 2.0 {
		t.Fatalf("after the change: %+v", a.App)
	}
	r.press("Undo change")
	if a := r.open; a.Title != "Counter" || a.run.State()["$n"] != 2.0 {
		t.Errorf("after undo: %+v", a.App)
	}

	// A button in the app may ask the model.
	r.answer.Store(`root = App("Counter", [Text("An idea")])`)
	r.press("Ask")
	r.h.Flush()
	r.h.Flush()
	r.tt.Frame()
	if !strings.Contains(r.asked.Load().(string), "Give me an idea") || !r.tt.HasText("An idea") {
		t.Errorf("after asking: %q", r.tt.Texts())
	}

	r.press("Delete app", "Cancel")
	if len(r.apps) != 1 {
		t.Fatal("Cancel deleted the app")
	}
	r.press("Delete app", "Delete")
	if left, err := r.store.List(); len(r.apps) != 0 || r.open != nil || len(left) != 0 || err != nil {
		t.Errorf("after deleting: %v, %v", left, err)
	}
}

func TestAppsStayAfterARestart(t *testing.T) {
	dir := t.TempDir()
	t.Run("first", func(t *testing.T) {
		r := start(t, dir)
		r.build("count things")
		r.press("Add one")
	}) // ends before the delay of a save has passed
	r := start(t, dir)
	if len(r.apps) != 1 || r.open == nil || r.open.Title != "Counter" || r.open.run.State()["$n"] != 1.0 {
		t.Errorf("open = %+v", r.open)
	}
}

func TestFailedBuild(t *testing.T) {
	dir := t.TempDir()
	r := start(t, dir)
	r.answer.Store("")
	r.build("count things")
	if r.open == nil || !strings.Contains(r.open.err, "the model is out") {
		t.Fatalf("open = %+v", r.open)
	}
	failed := r.open
	if r.show(failed); r.open != failed || len(r.apps) != 1 {
		t.Error("choosing it again dropped it")
	}
	r.answer.Store(counter)
	r.press("Try again")
	r.h.Flush()
	if failed.Title != "Counter" || failed.err != "" {
		t.Errorf("after trying again: %+v", failed.App)
	}

	// One given up on goes away, and its request comes back.
	r.answer.Store("I can't.")
	r.build("another thing")
	r.startNew()
	if len(r.apps) != 1 || r.draft != "another thing" {
		t.Errorf("%d apps, draft %q", len(r.apps), r.draft)
	}
	if saved, err := (store.Store{Dir: filepath.Join(dir, "apps")}).List(); len(saved) != 1 || err != nil {
		t.Errorf("saved = %v, %v", saved, err)
	}
}

func TestStop(t *testing.T) {
	r := start(t, t.TempDir())
	r.draft = "count things"
	r.press("Build app", "Stop")
	if len(r.apps) != 0 || r.open != nil || r.draft != "count things" {
		t.Errorf("%d apps, draft %q", len(r.apps), r.draft)
	}
	r.h.Flush()
	if len(r.apps) != 0 {
		t.Error("it came back")
	}
}

func TestSettingsAndMissingKey(t *testing.T) {
	r := start(t, t.TempDir())
	tt := screen(r.Plugin, r.settings, false)
	shoot(t, tt, "settings")
	if err := tt.Click("Test"); err != nil {
		t.Fatal(err)
	}
	r.h.Flush()
	if tt.Frame(); !tt.HasText("It works.") {
		t.Errorf("on screen: %q", tt.Texts())
	}

	r.key = ""
	if r.needsKey() {
		t.Error("a model on this machine needs no key")
	}
	if err := r.baseURL.Set(""); err != nil {
		t.Fatal(err)
	}
	r.draft = "count things"
	r.submit()
	if len(r.apps) != 0 || r.draft == "" {
		t.Error("it built without a key")
	}
	r.press("Open Settings")
	if r.fake.PageID != "settings.page" {
		t.Errorf("page = %q", r.fake.PageID)
	}
}

func TestGoKeyStaysWithProvider(t *testing.T) {
	r := start(t, t.TempDir())
	t.Setenv(keyEnv, "")
	t.Setenv(goKeyEnv, " go-test-key ")
	r.loadKey()
	if r.builder().APIKey != "" {
		t.Fatal("sent Go credential to custom provider")
	}
	if err := r.baseURL.Set(""); err != nil {
		t.Fatal(err)
	}
	if r.needsKey() || r.builder().APIKey != "go-test-key" {
		t.Fatal("Go key not loaded")
	}
	t.Setenv(keyEnv, "legacy")
	r.loadKey()
	if r.builder().APIKey != "legacy" {
		t.Fatal("lost precedence of original variable")
	}
}
