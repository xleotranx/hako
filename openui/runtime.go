package openui

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"time"
)

// ErrNoTool is what the host delivers for a Fetch of a tool it doesn't have.
// Wrap it to tell the model which tools there are.
var ErrNoTool = errors.New("no such tool")

// Effect is something the host has to do: a Fetch, an Event or a Wake.
type Effect interface{ effect() }

// Fetch asks the host to call Tool, and to give Deliver what it returns.
type Fetch struct {
	ID        uint64
	Statement string // the query or mutation
	Tool      string
	Args      map[string]any // the host's to keep
	Mutation  bool           // Tool is asked to change something
}

// The types of an Event that every library has.
const (
	EventMessage = "continue_conversation" // Message, for the assistant
	EventOpenURL = "open_url"              // Params["url"]
)

// Event is an action that the host carries out.
type Event struct {
	Type    string // EventMessage, EventOpenURL, or the name of one of the library's Actions
	Message string
	Params  map[string]any
	Form    string // the form around the control, or ""
	// Fields holds the values of that form by its name, or without one all state.
	Fields map[string]any
}

// Wake asks for Tick at a time, when a query is due to refresh.
type Wake struct{ At time.Time }

func (Fetch) effect() {}
func (Event) effect() {}
func (Wake) effect()  {}

// Runtime runs one program: its state, forms, data and actions. It starts
// nothing itself. Carry out the Effects that a method returns, and draw Tree
// again after it. Use a Runtime from one goroutine.
type Runtime struct {
	lib       *Library
	now       func() time.Time
	prog      *program
	streaming bool

	state    map[string]any
	pristine map[string]bool // state still at its default, which a new program may change

	queries   map[string]*queryState
	mutations map[string]*mutationState
	waiting   map[uint64]pending // plans, by the mutation they wait for
	lastID    uint64

	drawn    bool // root and problems are up to date
	root     *Element
	problems []Problem
}

type queryState struct {
	tool    string // last fetched
	result  any
	has     bool   // result came from a fetch
	asked   string // the tool and args last fetched, or "" to fetch again
	fetch   uint64 // in flight, or 0
	problem *Problem
	refresh time.Time
}

type mutationState struct {
	tool    string
	status  string // "idle", "loading", "success" or "error"
	data    any
	message string // of an error
	fetch   uint64 // in flight, or 0
	problem *Problem
}

type pending struct {
	steps []step
	form  string
}

// NewRuntime returns a Runtime without a program. state is what Changed
// returned when the program last ran, or nil.
func NewRuntime(lib *Library, state map[string]any) *Runtime {
	r := &Runtime{
		lib: lib, now: time.Now, prog: &program{},
		state: map[string]any{}, pristine: map[string]bool{},
		queries: map[string]*queryState{}, mutations: map[string]*mutationState{},
		waiting: map[uint64]pending{},
	}
	for name, v := range state {
		r.Write(name, v)
	}
	return r
}

// SetProgram runs src, keeping the state that the user changed. While
// streaming, src is all that has come so far: it can be drawn, but fetches
// nothing and acts on nothing.
func (r *Runtime) SetProgram(src string, streaming bool) []Effect {
	r.prog, r.streaming, r.drawn = parse(src, r.lib, streaming), streaming, false
	for name, v := range r.prog.state {
		if _, ok := r.state[name]; !ok || r.pristine[name] {
			r.state[name], r.pristine[name] = v, true
		}
	}
	if !streaming { // the rest of an edited program may still come
		maps.DeleteFunc(r.queries, func(name string, _ *queryState) bool { return r.prog.query(name) == nil })
		maps.DeleteFunc(r.mutations, func(name string, _ *mutationState) bool { return r.prog.mutation(name) == nil })
	}
	for _, q := range r.prog.queries {
		if r.queries[q.name] == nil {
			r.queries[q.name] = &queryState{}
		}
	}
	for _, m := range r.prog.mutations {
		if r.mutations[m.name] == nil {
			r.mutations[m.name] = &mutationState{status: "idle"}
		}
	}
	return r.wake(r.fetchQueries())
}

func (r *Runtime) evaluator() *evaluator {
	e := &evaluator{lib: r.lib, state: r.State}
	e.result = func(n resultNode) any { return r.resultOf(e, n) }
	return e
}

// resultOf is what a reference to a query or mutation reads.
func (r *Runtime) resultOf(e *evaluator, n resultNode) any {
	if m := r.mutations[n.name]; m != nil {
		var message any
		if m.message != "" {
			message = m.message
		}
		return map[string]any{"status": m.status, "data": m.data, "error": message}
	}
	if q := r.queries[n.name]; q != nil && q.has {
		return q.result
	}
	if q := r.prog.query(n.name); q != nil && q.defaults != nil {
		result := e.result
		e.result = nil // defaults read no results, which might read them back
		defer func() { e.result = result }()
		return e.eval(q.defaults, nil)
	}
	return nil
}

// Tree returns what to draw, or nil. It is worked out once for each change.
func (r *Runtime) Tree() *Element {
	if !r.drawn {
		e := r.evaluator()
		r.root, r.problems, r.drawn = e.root(r.prog), e.problems, true
	}
	return r.root
}

// reTag is a line that only starts or ends what a model wraps its answer in.
var reTag = regexp.MustCompile(`^</?\w+>$`)

// Doubts returns what the language lets pass, and is likely a mistake: lines
// that are no statements, names without one, statements that the page never
// uses, state that is set for nothing, calls of statements, and reads of
// fields that nothing has. There are none while streaming.
func (r *Runtime) Doubts() (out []Problem) {
	if r.streaming {
		return nil
	}
	add := func(code, statement, message string) {
		if len(out) < maxProblems {
			out = append(out, Problem{Source: "parser", Code: code, Statement: statement, Message: message, Severity: "warning"})
		}
	}
	for _, line := range r.prog.skipped {
		if line = trim(line); line != "" && !reTag.MatchString(line) {
			add("not-a-statement", "", "Left out a line that is not name = expression, where name is one word: "+clip(line, 80))
		}
	}
	unresolved := slices.Clone(r.prog.unresolved)
	slices.Sort(unresolved)
	for _, name := range slices.Compact(unresolved) {
		message := "No statement has the name " + name
		if _, ok := r.prog.state["$"+name]; ok {
			message += ". There is $" + name + ", if you mean that"
		}
		add("unresolved", name, message)
	}
	for _, name := range r.prog.orphans {
		add("unused", name, "The page never uses this statement")
	}
	for _, name := range r.prog.unclosed {
		add("unclosed", name, "This statement ends before all of its brackets are closed. Write it again, with every bracket closed")
	}
	calls := slices.Clone(r.prog.calls)
	slices.Sort(calls)
	for _, name := range slices.Compact(calls) {
		add("not-a-function", name, "A statement takes no arguments. Write its expression where it is used")
	}
	for _, message := range r.prog.noFields {
		add("misused", "", message)
	}
	for _, name := range r.prog.unread {
		add("unread", name, "A control or an action sets this, but nothing on the page reads it, so setting it does nothing")
	}
	for _, label := range r.prog.dead {
		add("dead-control", "", "What the user enters in "+label+" goes nowhere. Give it a $name as value, or an onChange that keeps $value")
	}
	for _, name := range r.prog.stale {
		add("stale", name, "A default is worked out only once, so this does not follow the $names in it. Write it as a statement without $")
	}
	return out
}

// Problems returns what is wrong with the program and its data, for the model
// to correct. There are none while streaming, when a program is not whole.
func (r *Runtime) Problems() []Problem {
	if r.streaming {
		return nil
	}
	r.Tree()
	out := slices.Concat(r.prog.problems, r.problems)
	for _, q := range r.prog.queries {
		if p := r.queries[q.name].problem; p != nil {
			out = append(out, *p)
		}
	}
	for _, m := range r.prog.mutations {
		if p := r.mutations[m.name].problem; p != nil {
			out = append(out, *p)
		}
	}
	return out
}

// Loading reports whether a fetch is in flight.
func (r *Runtime) Loading() bool {
	for _, q := range r.queries {
		if q.fetch != 0 {
			return true
		}
	}
	for _, m := range r.mutations {
		if m.fetch != 0 {
			return true
		}
	}
	return false
}

// State returns the value of a $name, which keeps its "$".
func (r *Runtime) State(name string) any { return r.state[name] }

// Changed returns the state that the user or an action set, as plain data to
// keep with the program for NewRuntime.
func (r *Runtime) Changed() map[string]any {
	out := map[string]any{}
	for name, v := range r.state {
		if !r.pristine[name] {
			if v, err := data(v); err == nil {
				out[name] = v
			}
		}
	}
	return out
}

// Write sets a $name, as when the user edits a control that has its Binding.
func (r *Runtime) Write(name string, v any) []Effect {
	v, err := data(v)
	if err != nil {
		return nil
	}
	r.set(name, v)
	return r.fetchQueries()
}

func (r *Runtime) set(name string, v any) {
	delete(r.pristine, name)
	if !isScalar(v) || r.state[name] != v {
		r.state[name] = v
		r.drawn = false
	}
}

// Field returns a field's value in the form of that name, or with form "" in
// the page's own (§5.3).
func (r *Runtime) Field(form, name string) any {
	fields := r.state
	if form != "" {
		fields, _ = r.state[form].(map[string]any)
	}
	if f, ok := fields[name].(map[string]any); ok {
		return f["value"]
	}
	return nil
}

// WriteField sets a field that has no Binding. component is the type of its
// control, such as "input", which the assistant is told.
func (r *Runtime) WriteField(form, name, component string, v any) []Effect {
	v, err := data(v)
	if err != nil {
		return nil
	}
	field := map[string]any{"value": v, "componentType": component}
	if form == "" {
		r.set(name, field)
		return r.fetchQueries()
	}
	fields, _ := r.state[form].(map[string]any)
	fields = maps.Clone(fields)
	if fields == nil {
		fields = map[string]any{}
	}
	fields[name] = field
	r.set(form, fields)
	return r.fetchQueries()
}

// Act runs the action of a control in a form, or "". With no action, it sends
// the control's label to the assistant (§6.3).
func (r *Runtime) Act(action *Plan, form, label string) []Effect {
	if r.streaming {
		return nil
	}
	if action == nil {
		return []Effect{r.event(EventMessage, label, nil, form)}
	}
	return r.run(action.steps, form)
}

func (r *Runtime) event(kind, message string, params map[string]any, form string) Event {
	fields := r.state
	if f, ok := r.state[form]; ok && form != "" {
		fields = map[string]any{form: f}
	}
	// What does not fit in an event is left out of it.
	plain := func(m map[string]any) map[string]any {
		v, _ := data(m)
		out, _ := v.(map[string]any)
		if out == nil {
			out = map[string]any{}
		}
		return out
	}
	return Event{Type: kind, Message: message, Params: plain(params), Form: form, Fields: plain(fields)}
}

// run takes the steps in order. The queries that they change are fetched once, after them.
func (r *Runtime) run(steps []step, form string) (out []Effect) {
	defer func() { out = append(out, r.fetchQueries()...) }()
	for i, s := range steps {
		switch s.kind {
		case stepSet:
			e := r.evaluator()
			if v := e.eval(s.value, s.env); !e.spent() && fits(v) {
				r.set(s.name, v)
			}
		case stepReset:
			for _, name := range s.names {
				r.state[name], r.pristine[name] = r.prog.state[name], true
			}
			r.drawn = false
		case stepAssistant:
			out = append(out, r.event(EventMessage, s.text, map[string]any{"context": s.context}, form))
		case stepOpenURL:
			out = append(out, r.event(EventOpenURL, "", map[string]any{"url": s.text}, form))
		case stepCustom:
			out = append(out, r.event(s.name, "", s.params, form))
		case stepRun:
			if q := r.queries[s.name]; q != nil {
				q.asked = ""
				continue
			}
			fetch, ok := r.mutate(s.name)
			if !ok {
				return out
			}
			// The rest waits for it, and does not run if it fails.
			r.waiting[fetch.ID] = pending{steps[i+1:], form}
			return append(out, fetch)
		}
	}
	return out
}

// fits reports whether v is small enough to keep as state. Setting a state to
// a list of itself doubles it each time.
func fits(v any) bool {
	left := maxValue
	var count func(v any, depth int) bool
	count = func(v any, depth int) bool {
		if left--; left < 0 || depth > maxLowerDepth {
			return false
		}
		switch v := v.(type) {
		case []any:
			return !slices.ContainsFunc(v, func(x any) bool { return !count(x, depth+1) })
		case map[string]any:
			for _, x := range v {
				if !count(x, depth+1) {
					return false
				}
			}
		case *Element:
			return count(v.Props, depth+1)
		}
		return true
	}
	return count(v, 0)
}

// mutate starts the mutation name, unless it is running.
func (r *Runtime) mutate(name string) (Fetch, bool) {
	m, s := r.prog.mutation(name), r.mutations[name]
	if m == nil || s.fetch != 0 {
		return Fetch{}, false
	}
	r.drawn = false
	tool, args, err := call(r.evaluator(), m.tool, m.args)
	if err != nil {
		s.tool = tool
		s.fail(name, err)
		return Fetch{}, false
	}
	r.lastID++
	*s = mutationState{tool: tool, status: "loading", fetch: r.lastID}
	return Fetch{ID: r.lastID, Statement: name, Tool: tool, Args: args, Mutation: true}, true
}

// call works out a tool's name and its arguments.
func call(e *evaluator, tool, args node) (string, map[string]any, error) {
	name := text(e.eval(tool, nil))
	v, err := data(e.eval(args, nil))
	if err == nil && e.spent() {
		err = errors.New("they take too long to work out")
	}
	if err != nil {
		return name, nil, fmt.Errorf("the arguments of %s are too large: %w", name, err)
	}
	m, _ := v.(map[string]any)
	if m == nil {
		m = map[string]any{}
	}
	return name, m, nil
}

// fetchQueries fetches the queries that never ran, whose tool or arguments
// changed, or that were asked to run again (§6.1).
func (r *Runtime) fetchQueries() []Effect {
	if r.streaming {
		return nil
	}
	var out []Effect
	e := r.evaluator()
	for _, q := range r.prog.queries {
		if r.prog.cyclic[q.name] || slices.ContainsFunc(q.waits, func(name string) bool {
			s := r.queries[name]
			return s == nil || !s.has
		}) {
			continue
		}
		s := r.queries[q.name]
		tool, args, err := call(e, q.tool, q.args)
		if tool == "" {
			continue
		}
		key, _ := json.Marshal([]any{tool, args})
		if s.asked == string(key) {
			continue
		}
		s.tool, s.asked, s.refresh, r.drawn = tool, string(key), time.Time{}, false
		if err != nil {
			s.fetch, s.problem = 0, toolProblem("query", q.name, tool, err)
			continue
		}
		r.lastID++
		s.fetch = r.lastID
		out = append(out, Fetch{ID: s.fetch, Statement: q.name, Tool: tool, Args: args})
	}
	return out
}

func toolProblem(source, statement, tool string, err error) *Problem {
	p := &Problem{Source: source, Code: "tool-error", Statement: statement, Tool: tool, Message: err.Error()}
	if errors.Is(err, ErrNoTool) {
		p.Code = "tool-not-found"
	}
	return p
}

func (m *mutationState) fail(name string, err error) {
	*m = mutationState{status: "error", message: err.Error(), problem: toolProblem("mutation", name, m.tool, err)}
}

// Deliver gives the Fetch of that ID its result: plain data, or anything that
// encodes as JSON. One whose arguments have changed since is dropped.
func (r *Runtime) Deliver(id uint64, result any, err error) []Effect {
	if err == nil {
		result, err = data(result)
	}
	rest, ran := r.waiting[id]
	delete(r.waiting, id)
	for name, m := range r.mutations {
		if m.fetch != id {
			continue
		}
		r.drawn = false
		if err != nil {
			m.fail(name, err)
			return nil
		}
		*m = mutationState{status: "success", data: result}
		if ran {
			return r.run(rest.steps, rest.form)
		}
		return nil
	}
	for name, s := range r.queries {
		if s.fetch != id {
			continue
		}
		r.drawn = false
		s.fetch = 0
		if err != nil {
			s.problem = toolProblem("query", name, s.tool, err)
		} else {
			s.result, s.has, s.problem = result, true, nil
		}
		q := r.prog.query(name)
		if q == nil {
			return nil
		}
		if secs := toNumber(r.evaluator().eval(q.refresh, nil)); secs > 0 {
			s.refresh = r.now().Add(max(time.Duration(min(secs, 1e9)*float64(time.Second)), minRefresh))
		}
		return r.wake(r.fetchQueries())
	}
	return nil
}

// wake adds a Wake for the next refresh, if any.
func (r *Runtime) wake(out []Effect) []Effect {
	var next time.Time
	for _, s := range r.queries {
		if !s.refresh.IsZero() && (next.IsZero() || s.refresh.Before(next)) {
			next = s.refresh
		}
	}
	if next.IsZero() {
		return out
	}
	return append(out, Wake{next})
}

// Tick runs the queries that are due to refresh.
func (r *Runtime) Tick() []Effect {
	if r.streaming {
		return nil // SetProgram asks for a Wake again
	}
	now := r.now()
	for _, s := range r.queries {
		if !s.refresh.IsZero() && !s.refresh.After(now) {
			s.asked, s.refresh = "", time.Time{}
		}
	}
	return r.wake(r.fetchQueries())
}

// Refresh runs every query again, as after the host's data changed.
func (r *Runtime) Refresh() []Effect {
	for _, s := range r.queries {
		s.asked = ""
	}
	return r.fetchQueries()
}

// clip returns s, cut to at most n characters.
func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
