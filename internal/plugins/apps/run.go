package apps

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"

	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xleotranx/hako/builder"
	"github.com/xleotranx/hako/internal/engine"
	"github.com/xleotranx/hako/internal/store"
	"github.com/xleotranx/hako/miniapp"
	"github.com/xleotranx/hako/openui"

	"github.com/egoist/mygo/ui"
	"github.com/xleotranx/wada-kit/contract/shell"
	"github.com/xleotranx/wada-kit/kernel"
	"github.com/xleotranx/wada-kit/native"
)

const (
	saveDelay = 400 * time.Millisecond
	drawEvery = 60 * time.Millisecond // while an app streams in
)

// app is an app the user built, or that is being built.
type app struct {
	editor       *editor
	exec         execution
	store.App    // Source is "" until it is first built
	run          *miniapp.App
	scope        *kernel.Scope // of the request that is running, or nil
	since        time.Time     // when that started
	checking     bool          // the first answer is there to use, and is being checked
	err          string
	retry        func() // what to do again after err, or nil
	undoWorkflow *store.Workflow
	undo         string // the program before the last change, or ""
	change       string // the draft of the next change
	task         kernel.Task
	saveTask     kernel.Task
}

func (a *app) busy() bool { return a.scope != nil }

// host does for an app what it can't do itself.
type host struct {
	p *Plugin
	a *app
}

func (h host) Event(e openui.Event) {
	if h.a.Workflow != nil {
		return
	}
	if e.Type != openui.EventMessage {
		return
	}
	ask := "The user pressed a button in the app that asks you: " + e.Message
	if data, err := json.Marshal(e.Fields); err == nil && len(e.Fields) > 0 {
		ask += "\nWhat they entered: " + clip(string(data), 8000)
	}
	ask += "\nPut your answer on the page."
	h.p.ctx.Post(func() {
		a := h.a
		if !a.busy() && a.Source != "" && a.Workflow == nil && slices.Contains(h.p.apps, a) {
			h.p.write(a, ask, false)
		}
	})
}

func (h host) Changed() {
	p, a := h.p, h.a
	if a.Source == "" {
		return
	}
	kernel.Go(p.ctx, &a.saveTask, func(ctx context.Context) (struct{}, error) {
		select {
		case <-ctx.Done():
		case <-time.After(saveDelay):
		}
		return struct{}{}, ctx.Err()
	}, func(_ struct{}, err error) {
		if err == nil {
			p.saveState(a)
		}
	})
}

// show opens a, and runs its program with what the user entered in it.
func (p *Plugin) show(a *app) {
	if p.open != a {
		p.leave()
	}
	if a.run == nil {
		a.run = miniapp.New(host{p, a}, maps.Clone(a.State))
		if a.Source != "" {
			a.run.SetProgram(a.Source, false)
		}
	}
	p.open = a
	p.host.ShowPage(pageID)
}

// startNew goes to the page for a new app.
func (p *Plugin) startNew() {
	p.leave()
	p.open, p.focus = nil, true
	p.host.ShowPage(pageID)
}

// leave drops the open app if it was never built. Its request comes back to be
// written anew.
func (p *Plugin) leave() {
	if a := p.open; a != nil && a.Source == "" && !a.busy() {
		p.remove(a)
		p.draft = a.Request
	}
}

func (p *Plugin) remove(a *app) {
	p.apps = slices.DeleteFunc(p.apps, func(o *app) bool { return o == a })
	if p.open == a {
		p.open = nil
	}
}

func (p *Plugin) save(a *app) {
	if err := p.store.Save(a.App); err != nil {
		p.tell("Couldn't save "+a.Title, err)
	}
}

// saveState saves what the user entered in a, if it changed.
func (p *Plugin) saveState(a *app) {
	if a.run == nil || a.Source == "" || !slices.Contains(p.apps, a) {
		return
	}
	if now := a.run.State(); (len(now) > 0 || len(a.State) > 0) && !reflect.DeepEqual(now, a.State) {
		a.State = now
		p.save(a)
	}
}

func (p *Plugin) saveAll() {
	for _, a := range p.apps {
		p.saveState(a)
	}
}

func (p *Plugin) deleteApp(a *app) {
	if err := p.store.Delete(a.ID); err != nil {
		p.tell("Couldn't delete "+a.Title, err)
		return
	}
	p.stop(a)
	if a.editor != nil {
		a.editor.task.Cancel()
	}
	a.disposeRuns()
	a.saveTask.Cancel()
	p.remove(a)
}

// submit does what ⌘↵ is for on the page.
func (p *Plugin) submit() {
	if p.host.Page() != pageID {
		return
	}
	if p.open != nil {
		p.changeApp(p.open, p.open.change)
		return
	}
	p.buildApp()
}

// buildApp makes a new app of the draft, and shows it as the model writes it.
func (p *Plugin) buildApp() {
	request := strings.TrimSpace(p.draft)
	if request == "" || p.needsKey() {
		return
	}
	p.draft = ""
	a := &app{App: store.App{ID: fmt.Sprintf("app-%d", time.Now().UnixNano()), Title: "New app", Request: request}}
	p.apps = slices.Insert(p.apps, 0, a)
	p.show(a)
	p.write(a, "", true)
}

// changeApp has the model change a, whose data stays.
func (p *Plugin) changeApp(a *app, change string) {
	change = strings.TrimSpace(change)
	if change == "" || a.exec.writing || a.editor != nil || a.busy() || a.Source == "" || !slices.Contains(p.apps, a) {
		return
	}
	a.change = ""
	p.write(a, change, true)
}

// stop gives up the request that is running. What was there before it stays.
func (p *Plugin) stop(a *app) {
	if !a.busy() {
		return
	}
	a.task.Cancel()
	a.scope.Dispose()
	a.scope, a.checking = nil, false
	if a.Source == "" {
		if p.open == a {
			p.leave()
		}
		p.remove(a)
	}
}

// write has the model write the program of a, or change the one there is. The
// first answer is the user's to use while the model checks it.
func (p *Plugin) write(a *app, change string, userRequest bool) {
	scope := p.ctx.NewScope()
	a.scope, a.since, a.checking, a.err = scope, time.Now(), false, ""
	a.retry = func() { p.write(a, change, userRequest) }
	base, b := a.Source, p.builder()
	previous := a.Workflow
	g := generation{base: base, current: previous, report: p.binding(a, &store.Workflow{}).Report, inbox: p.inbox(a)}
	if previous != nil {
		g.folder, g.workbook = previous.Folder, previous.Workbook
	}
	instruction := change
	if base == "" {
		instruction = a.Request
	}
	if userRequest {
		g.inputs(instruction)
	}

	use := func(src string) {
		a.run.SetProgram(src, false)
		a.Source, a.undo, a.undoWorkflow = src, base, previous
		a.Title = cmp.Or(a.run.Title(), "Untitled app")
		p.save(a)
	}
	job := builder.Job{
		Request: a.Request, Base: base, Change: change, System: g.prompt(),
		Drawing: latest(scope, func(src string) {
			if a.scope == scope && !a.checking {
				view, _, _ := splitReply(src)
				a.run.SetProgram(view, true)
			}
		}),
		Usable: func(src string) {
			scope.Post(func() {
				if a.scope == scope {
					a.checking = true
					use(src)
				}
			})
		},
	}
	kernel.Go(scope, &a.task, func(ctx context.Context) (string, error) {
		job.Compile = func(reply string) (string, bool, error) { return g.compile(ctx, reply) }
		src, err := b.Build(ctx, job)
		if err != nil || g.next == nil {
			return src, err
		}
		if g.report == "" {
			return "", errors.New("no data directory for this app")
		}
		if g.next.Folder == g.inbox {
			if err = os.MkdirAll(g.inbox, 0700); err != nil {
				return "", err
			}
		}
		return src, nil
	}, func(src string, err error) {
		a.scope, a.checking = nil, false
		scope.Dispose()

		if err != nil {
			a.err = errorText(err)
			if a.Source == "" {
				a.run.SetProgram("", false) // not the half that came
			}
			p.tellDone(a, a.Title+" needs another try", native.ToastError)
			return
		}
		a.retry = nil
		if g.next != nil {
			a.disposeRuns()
			a.Workflow = g.next
			use(src)
			p.arm(a)
			if previous == nil {
				p.execute(a, openui.Fetch{Tool: "report.run", Mutation: true}, "Setup", func(_ engine.Result, err error) {
					if err == nil {
						p.tellDone(a, a.Title+" is ready", native.ToastSuccess)
					}
				})
				return
			} else {
				a.run.Refresh()
			}
		} else if src != a.Source {
			use(src)
		}
		p.tellDone(a, a.Title+" is ready", native.ToastSuccess)
	})
}

// latest returns a function for any goroutine that has show run on the UI
// thread with the latest text, and not more often than it can be seen.
func latest(scope *kernel.Scope, show func(text string)) func(text string) {
	var (
		mu      sync.Mutex
		text    string
		pending bool
	)
	return func(now string) {
		mu.Lock()
		defer mu.Unlock()
		if text = now; pending {
			return
		}
		pending = scope.Spawn(func(ctx context.Context) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(drawEvery):
			}
			mu.Lock()
			now := text
			pending = false
			mu.Unlock()
			scope.Post(func() { show(now) })
		})
	}
}

// tellDone tells a user who went elsewhere while a was being built.
func (p *Plugin) tellDone(a *app, title, kind string) {
	if !p.host.Foreground() {
		p.host.Notify(shell.Notice{ID: "app:" + a.ID, Title: title})
	} else if p.open != a || p.host.Page() != pageID {
		p.host.Toast(ui.Toast{Title: title, Type: kind})
	}
}

// undo goes back to the program before the last change. The user's data stays.
func (p *Plugin) undo(a *app) {
	if a.undo == "" || a.busy() || a.exec.writing {
		return
	}
	if a.Workflow != a.undoWorkflow {
		if a.undoWorkflow != nil && a.Workflow != nil {
			a.undoWorkflow.History, a.undoWorkflow.Revision = a.Workflow.History, a.Workflow.Revision
			a.undoWorkflow.Fingerprint = ""
		}
		a.disposeRuns()
		a.Workflow = a.undoWorkflow
		p.arm(a)
	}
	a.Source, a.undo, a.err = a.undo, "", ""
	a.run.SetProgram(a.Source, false)
	a.run.Refresh()
	a.Title = cmp.Or(a.run.Title(), a.Title)
	p.save(a)
}

func clip(s string, limit int) string {
	if r := []rune(s); len(r) > limit {
		return string(r[:limit]) + "…"
	}
	return s
}
