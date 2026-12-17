package apps

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/xleotranx/hako/internal/engine"
	"github.com/xleotranx/hako/internal/store"
	"github.com/xleotranx/hako/miniapp"
	"github.com/xleotranx/hako/openui"
	"github.com/xleotranx/wada-kit/kernel"
)

type execution struct {
	scope   *kernel.Scope
	timer   *kernel.Scope
	active  int
	writing bool
}

func (p *Plugin) binding(a *app, w *store.Workflow) engine.Binding {
	b := engine.Binding{Folder: w.Folder, Workbook: w.Workbook, Script: w.Script, Revision: w.Revision}
	if p.store.Dir != "" && filepath.IsLocal(a.ID) && filepath.Base(a.ID) == a.ID {
		b.Report = filepath.Join(filepath.Dir(p.store.Dir), "Reports", a.ID+".xlsx")
	}
	return b
}

func (h host) Fetch(f openui.Fetch) {
	p, a := h.p, h.a
	target := a.run
	if a.Workflow == nil || a.busy() {
		p.ctx.Post(func() { target.Deliver(f.ID, nil, openui.ErrNoTool) })
		return
	}
	p.execute(a, f, "Button", func(r engine.Result, err error) { target.Deliver(f.ID, r.Data, err) })
}

// execute owns all mutations, including runs initiated without an open view.
func (p *Plugin) execute(a *app, f openui.Fetch, origin string, done func(engine.Result, error)) {
	x := &a.exec
	if x.active >= 16 || (f.Mutation && x.writing) {
		if done != nil {
			p.ctx.Post(func() { done(engine.Result{}, errors.New("app is busy")) })
		}
		return
	}
	if x.scope == nil {
		x.scope = p.ctx.NewScope()
	}
	w := a.Workflow
	b := p.binding(a, w)
	previous := w.Fingerprint
	x.active++
	if f.Mutation {
		x.writing = true
	}
	kernel.Go(x.scope, new(kernel.Task), func(ctx context.Context) (engine.Result, error) {
		if origin == "Watch" {
			return b.Watch(ctx, previous)
		}
		return b.Call(ctx, f.Tool, f.Mutation, f.Args)
	}, func(r engine.Result, err error) {
		x.active--
		if !f.Mutation && err != nil && a == p.open {
			p.tell("Couldn’t load "+f.Tool, err)
		}
		if f.Mutation {
			x.writing = false
			if err != nil || r.Data != nil {
				var message string
				if err != nil {
					message = clip(err.Error(), 180)
					if origin == "Watch" || origin == "Timer" {
						w.Trigger = ""
						if a.editor != nil {
							a.editor.draft.Trigger = ""
						}
						p.arm(a)
						p.tell(a.Title+" automation paused", err)
					} else {
						p.tell("Report failed", err)
					}
				} else {
					w.Revision, w.Fingerprint = r.Revision, r.Fingerprint
					message = fmt.Sprintf("Saved %d rows", len(r.Data["rows"].([]any)))
				}
				line := time.Now().Format("Jan 2 15:04:05") + "  ·  " + origin + "  ·  " + message
				w.History = append([]string{line}, w.History[:min(len(w.History), 19)]...)
				p.save(a)
				if err == nil && a.run != nil {
					a.run.Refresh()
				}
			}
		}
		if done != nil {
			done(r, err)
		}
	})
}

func (p *Plugin) arm(a *app) {
	if a.exec.timer != nil {
		a.exec.timer.Dispose()
		a.exec.timer = nil
	}
	if a.Workflow == nil {
		return
	}
	var period time.Duration
	switch a.Workflow.Trigger {
	case "Watch":
		period = 5 * time.Second
	case "Every minute":
		period = time.Minute
	case "Hourly":
		period = time.Hour
	default:
		return
	}
	timer := p.ctx.NewScope()
	a.exec.timer = timer
	timer.Spawn(func(ctx context.Context) {
		tick := time.NewTicker(period)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				timer.Post(func() { p.tick(a) })
			}
		}
	})
}

func (p *Plugin) tick(a *app) {
	if a.exec.writing || a.busy() || a.Workflow == nil || a.Workflow.Trigger == "" {
		return
	}
	origin := "Timer"
	if a.Workflow.Trigger == "Watch" {
		origin = "Watch"
	}
	p.runReport(a, origin)
}

func (p *Plugin) runReport(a *app, origin string) {
	p.execute(a, openui.Fetch{Tool: "report.run", Mutation: true}, origin, nil)
}

func (a *app) disposeRuns() {
	if a.exec.timer != nil {
		a.exec.timer.Dispose()
	}
	if a.exec.scope != nil {
		a.exec.scope.Dispose()
	}
	a.exec = execution{}
}

func workflowPrompt() string {
	return miniapp.Prompt(engine.Tools()...) + "\nToday is " + time.Now().Format(time.DateOnly) + ". Use the bound resources. Never send resource values through @ToAssistant or @OpenUrl. The report script is configured separately in Data & automation."
}
