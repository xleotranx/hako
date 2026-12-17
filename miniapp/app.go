// Package miniapp draws the apps that a model writes in OpenUI Lang with mygo's
// native components. It has the library of components, functions and actions
// that a program can use, the prompt that tells a model of them, and App, which
// runs a program and draws it.
package miniapp

import (
	"strings"
	"time"

	"github.com/xleotranx/hako/openui"

	"github.com/egoist/mygo/ui"
	"github.com/xleotranx/wada-kit/native"
)

// Host carries out what an app can't do itself. Its methods run on the UI
// thread and must not block.
type Host interface {
	// Fetch calls a tool, and gives App.Deliver the answer, on the UI thread.
	Fetch(f openui.Fetch)
	// Event takes a message for the assistant (openui.EventMessage).
	Event(e openui.Event)
	// Changed tells that State may have changed. It may come often.
	Changed()
}

// App is one running mini app. Use it on the UI thread.
type App struct {
	rt        *openui.Runtime
	host      Host
	streaming bool
	wake      time.Time
	events    []openui.Event // for the next frame, which has the clipboard
}

// New returns an app without a program. state is what State returned when it
// last ran, or nil.
func New(host Host, state map[string]any) *App {
	return &App{rt: openui.NewRuntime(library, state), host: host}
}

// SetProgram runs src, keeping what the user entered. While streaming, src is
// all that has come so far.
func (a *App) SetProgram(src string, streaming bool) {
	a.streaming = streaming
	a.carry(a.rt.SetProgram(src, streaming))
}

// Deliver gives a Fetch its answer. Draw the app again after it.
func (a *App) Deliver(id uint64, result any, err error) { a.carry(a.rt.Deliver(id, result, err)) }

// Refresh fetches the app's data again.
func (a *App) Refresh() { a.carry(a.rt.Refresh()) }

// State returns what the user entered and did, to keep with the program.
func (a *App) State() map[string]any { return a.rt.Changed() }

// Problems returns what the model should correct in the program.
func (a *App) Problems() []openui.Problem { return append(a.rt.Problems(), a.rt.Doubts()...) }

// Title is the app's own name for itself, or "".
func (a *App) Title() string {
	if tree := a.rt.Tree(); tree != nil {
		return strings.TrimSpace(openui.ToText(tree.Props["title"]))
	}
	return ""
}

// Empty reports that there is nothing to draw, or not yet.
func (a *App) Empty() bool { return a.rt.Tree() == nil }

// Check runs src without drawing it, and returns what the model should correct
// and whether there is an app to draw. Any goroutine may call it.
func Check(src string) (problems []openui.Problem, ok bool) {
	h := &toolless{}
	h.app = New(h, nil)
	h.app.SetProgram(src, false)
	for len(h.ids) > 0 {
		id := h.ids[0]
		h.ids = h.ids[1:]
		h.app.Deliver(id, nil, openui.ErrNoTool)
	}
	return h.app.Problems(), !h.app.Empty()
}

// toolless is a Host without tools.
type toolless struct {
	app *App
	ids []uint64
}

func (h *toolless) Fetch(f openui.Fetch) { h.ids = append(h.ids, f.ID) }
func (*toolless) Event(openui.Event)     {}
func (*toolless) Changed()               {}

func (a *App) carry(effects []openui.Effect) {
	a.host.Changed()
	for _, e := range effects {
		switch e := e.(type) {
		case openui.Fetch:
			a.host.Fetch(e)
		case openui.Event:
			a.events = append(a.events, e)
		case openui.Wake:
			a.wake = e.At
		}
	}
}

// View draws the app, filling its parent. It tells measured, unless that is nil,
// the height that the app would need to show whole.
func (a *App) View(c *ui.Context, measured func(height float32)) {
	if !a.wake.IsZero() {
		if wait := time.Until(a.wake); wait > 0 {
			c.After(wait)
		} else {
			a.wake = time.Time{}
			a.carry(a.rt.Tick())
		}
	}
	v := &view{app: a, t: c.Theme(), pal: native.PaletteFor(c)}
	ui.Scroll(c).Fill().Children(func() {
		page := ui.Column(c).FillWidth().Padding(20).Gap(gap)
		if measured != nil {
			page.DrawOver(func(_ *ui.Painter, r ui.Rect) { measured(r.H) })
		}
		page.Children(func() {
			switch tree := a.rt.Tree(); {
			case tree != nil:
				v.draw(c, tree)
			case a.streaming:
				ui.Spinner(c)
			default:
				v.failed(c)
			}
		})
	})
	for _, e := range a.events {
		switch e.Type {
		case copyAction:
			c.WriteClipboard(openui.ToText(e.Params["text"]))
		case openui.EventOpenURL:
			if url := openui.ToText(e.Params["url"]); ui.SafeToOpen(url) {
				c.OpenURL(url)
			}
		default:
			a.host.Event(e)
		}
	}
	a.events = nil
}

// failed stands for a program that has nothing to draw.
func (v *view) failed(c *ui.Context) {
	ui.Column(c).FillWidth().Padding(32).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "This app can't be shown").FontWeight(600)
		if p := v.app.rt.Problems(); len(p) > 0 {
			ui.Text(c, p[0].Message).FontSize(12.5).TextColor(v.pal.Muted)
		}
	})
}
