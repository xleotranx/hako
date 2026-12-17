package openui

import (
	"maps"
	"slices"
	"strconv"
	"strings"
)

// program is a parsed source text (§2).
type program struct {
	root     *Element
	rootExpr node // the entry, when only running tells its component

	state     map[string]any // the default of each $name
	queries   []*query
	mutations []*mutation
	cyclic    map[string]bool // the queries that can never run

	problems   []Problem
	unresolved []string
	skipped    []string // lines that are no statements
	orphans    []string // the value statements that the entry does not reach
	calls      []string // the statements that are called as functions
	dead       []string // the controls that keep nothing
	unclosed   []string // the statements that lack a closing bracket
	noFields   []string // about data that is used as what it is not
	unread     []string // the state that controls or actions set and nothing reads
	stale      []string // the state whose default is worked out from other state
	incomplete bool     // the text ends inside a string or a bracket
}

type query struct {
	name                          string
	tool, args, defaults, refresh node
	waits                         []string // the queries whose results tool and args read
}

type mutation struct {
	name       string
	tool, args node
}

func (p *program) query(name string) *query {
	if i := slices.IndexFunc(p.queries, func(q *query) bool { return q.name == name }); i >= 0 {
		return p.queries[i]
	}
	return nil
}

func (p *program) mutation(name string) *mutation {
	if i := slices.IndexFunc(p.mutations, func(m *mutation) bool { return m.name == name }); i >= 0 {
		return p.mutations[i]
	}
	return nil
}

// parse reads a whole source text. While streaming, src is what has come so
// far, and its last statement may not be whole.
//
// A chunk parses everything again, which a program is small enough for, so
// that a stream ends as a whole parse does (§4).
func parse(src string, lib *Library, streaming bool) *program {
	fatal := func(code, message string) *program {
		return &program{problems: []Problem{{Source: "parser", Code: code, Message: message}}}
	}
	if len(src) > maxSource {
		return fatal("too-large", "The program is too long to run")
	}
	prepared := prepare(src)
	closed, incomplete := autoClose(prepared)
	var skipped []string
	written := splitLines(closed, func(line string) { skipped = append(skipped, line) })
	if len(written) == 0 {
		p := fatal("parse-failed", "The response has no statements. Write name = Component(...), one on each line, starting with root")
		if prepared == "" {
			p.problems = nil
		}
		p.incomplete = incomplete || prepared == ""
		return p
	}

	index := make(map[string]int, len(written)) // into statements
	statements := make([]statement, 0, len(written))
	for i, s := range written {
		at, ok := index[s.name]
		switch {
		case !ok:
			index[s.name] = len(statements)
			statements = append(statements, s)
		case streaming && incomplete && i == len(written)-1:
			// Cut short, it does not replace a whole one (§4, rule 3).
		default:
			statements[at] = s
		}
	}

	l := &lowering{
		report:   report{source: "parser", partial: incomplete},
		lib:      lib,
		exprs:    make(map[string]node, len(statements)),
		reached:  map[string]bool{},
		visiting: map[string]bool{},
		memo:     map[memoKey]lowered{},
	}
	for _, s := range statements {
		l.exprs[s.name] = s.expr
	}
	p := &program{state: map[string]any{}, cyclic: map[string]bool{}, incomplete: incomplete, skipped: skipped}
	entry, fallback := p.lowerEntry(l, statements)
	p.lowerRest(l, statements)
	p.findCycles(l)

	// A $name that is used and not declared is declared as null. While
	// streaming, the one that the text ends with may be half of its name.
	growing := ""
	if i := strings.LastIndexByte(src, '$'); streaming && i >= 0 && wordEnd(src, i+1) == len(src) {
		growing = src[i:]
	}
	for _, s := range statements {
		walk(s.expr, func(n node) {
			if name, ok := n.(stateNode); ok && string(name) != growing {
				if _, declared := p.state[string(name)]; !declared {
					p.state[string(name)] = nil
				}
			}
		})
	}

	l.statement = entry
	p.checkEntry(l, entry, fallback)
	if entry != "" {
		for _, s := range statements {
			if s.name != entry && s.kind() == valueStatement && !l.reached[s.name] {
				p.orphans = append(p.orphans, s.name)
			}
		}
		p.unread, p.stale = unread(statements, l.reached, lib)
		for _, s := range statements {
			p.calls = append(p.calls, s.calls...)
			if s.name == entry || l.reached[s.name] {
				p.dead = append(p.dead, deadControls(s.expr, lib)...)
			}
			if s.unclosed {
				p.unclosed = append(p.unclosed, s.name)
			}
		}
		if !streaming {
			p.noFields = noFields(p, lib)
		}
	}
	p.problems, p.unresolved = l.problems, l.unresolved
	return p
}

// deadControls returns the controls in n, as written, that neither bind a
// $variable nor have an action.
func deadControls(n node, lib *Library) (dead []string) {
	walk(n, func(n node) {
		c, ok := n.(*callNode)
		if !ok || c.at {
			return
		}
		takes := ""
		for i, p := range lib.Components[c.name] {
			given := i < len(c.args) && !isNull(c.args[i])
			if given && p.Type.Kind == Action {
				return
			}
			if p.Bindable && !p.Alone {
				if given {
					switch c.args[i].(type) {
					case stateNode, *assignNode:
						return
					}
				}
				takes = p.Name
			}
		}
		if takes != "" {
			label := c.name
			if len(c.args) > 0 {
				if l, ok := c.args[0].(litNode); ok {
					label += "(" + strconv.Quote(toString(l.v)) + ")"
				}
			}
			dead = append(dead, label)
		}
	})
	return dead
}

// unread returns the state that the reached statements set and never read, so
// that setting it shows nothing, and the state that they read and whose default
// is worked out from other state, which it doesn't follow.
func unread(statements []statement, reached map[string]bool, lib *Library) (names, stale []string) {
	set, uses := map[string]int{}, map[string]int{}
	for _, s := range statements {
		if s.kind() == valueStatement && s.name != "root" && !reached[s.name] {
			continue
		}
		walk(s.expr, func(n node) {
			switch n := n.(type) {
			case stateNode:
				uses[string(n)]++
			case *callNode:
				targets := n.args
				switch {
				case !n.at:
					for i, a := range n.args {
						params := lib.Components[n.name]
						if t, ok := a.(stateNode); ok && i < len(params) && params[i].Bindable && !params[i].Alone {
							uses[string(t)]--
							set[string(t)]++
						}
					}
					return
				case n.name == "Set":
					targets = targets[:min(len(targets), 1)]
				case n.name != "Reset":
					return
				}
				for _, t := range targets {
					if t, ok := t.(stateNode); ok {
						uses[string(t)]-- // walk comes to it as well
						if n.name == "Set" {
							set[string(t)]++
						}
					}
				}
			}
		})
	}
	for _, name := range slices.Sorted(maps.Keys(set)) { // some have no statement
		if set[name] > 0 && uses[name] == 0 {
			names = append(names, name)
		}
	}
	for _, s := range statements {
		if s.kind() == stateStatement && uses[s.name] > 0 {
			follows := false
			walk(s.expr, func(n node) {
				_, ok := n.(stateNode)
				follows = follows || ok
			})
			if follows {
				stale = append(stale, s.name)
			}
		}
	}
	return names, stale
}

type statementKind int

const (
	valueStatement statementKind = iota
	stateStatement
	queryStatement
	mutationStatement
)

// kind classifies s (§2.1).
func (s statement) kind() statementKind {
	if c, ok := s.expr.(*callNode); ok && c.name == "Query" {
		return queryStatement
	} else if ok && c.name == "Mutation" {
		return mutationStatement
	}
	if s.name[0] == '$' {
		return stateStatement
	}
	return valueStatement
}

// lowerEntry finds the entry (§2.2) and works out its tree. fallback tells that
// it is the first call of the library's root component, for want of a root.
func (p *program) lowerEntry(l *lowering, statements []statement) (entry string, fallback bool) {
	if _, ok := l.exprs["root"]; ok {
		entry = "root"
	} else {
		i := slices.IndexFunc(statements, func(s statement) bool {
			c, ok := s.expr.(*callNode)
			return ok && !c.at && c.name == l.lib.Root && s.kind() == valueStatement
		})
		if i < 0 {
			return "", false
		}
		entry, fallback = statements[i].name, true
	}
	l.visiting[entry] = true
	l.within(entry, func() {
		switch v := l.value(l.exprs[entry]).(type) {
		case *Element:
			named := *v
			named.Statement = entry
			p.root = &named
		case expr:
			walk(v.n, func(n node) {
				if c, ok := n.(*callNode); ok && !c.at {
					p.rootExpr = v.n
				}
			})
		}
	})
	delete(l.visiting, entry)
	return entry, fallback
}

func (p *program) checkEntry(l *lowering, entry string, fallback bool) {
	const hint = "Start the program with root = …"
	switch {
	case entry == "":
		l.add("no-root", l.lib.Root, "", "No root statement", hint)
	case fallback:
		l.add("no-root", l.lib.Root, "", "No root statement. Rendering the first statement that calls the root component "+l.lib.Root, hint)
		if last := &l.problems[len(l.problems)-1]; p.root != nil && last.Code == "no-root" {
			last.Severity = "warning"
		}
	case p.root == nil && p.rootExpr == nil && !l.callsComponent(entry):
		l.add("no-root", l.lib.Root, "", "root does not evaluate to a component", hint)
	}
}

// callsComponent reports whether the statement name is a component call that
// was left out, which has its own problem.
func (l *lowering) callsComponent(name string) bool {
	for seen := map[string]bool{}; !seen[name]; {
		seen[name] = true
		switch n := l.exprs[name].(type) {
		case refNode:
			name = string(n)
		case *callNode:
			return !n.at && !isSource(n.name)
		}
	}
	return false
}

// lowerRest lowers the state, queries and mutations.
func (p *program) lowerRest(l *lowering, statements []statement) {
	defaults := &evaluator{lib: l.lib, state: func(name string) any { return p.state[name] }}
	for _, s := range statements {
		kind := s.kind()
		if kind == valueStatement {
			continue
		}
		if kind != stateStatement && len(p.queries)+len(p.mutations) >= maxSources {
			l.cutOff("too-large", "Too many queries and mutations; the rest is left out", "")
			continue
		}
		l.within(s.name, func() {
			if kind == stateStatement {
				p.state[s.name] = stateDefault(defaults, l.value(s.expr))
				return
			}
			args := make([]node, 4)
			for i, a := range s.expr.(*callNode).args {
				if i < len(args) {
					args[i] = l.expr(a, nil)
				}
			}
			if kind == mutationStatement {
				p.mutations = append(p.mutations, &mutation{s.name, args[0], args[1]})
				return
			}
			q := &query{name: s.name, tool: args[0], args: args[1], defaults: args[2], refresh: args[3]}
			for _, a := range args[:2] {
				walk(a, func(n node) {
					if r, ok := n.(resultNode); ok && !r.mutation && !slices.Contains(q.waits, r.name) {
						q.waits = append(q.waits, r.name)
					}
				})
			}
			p.queries = append(p.queries, q)
		})
	}
	l.problems = append(l.problems, defaults.problems...)
}

// stateDefault works out a default once (§5.1), from the functions and the
// defaults declared before it.
func stateDefault(e *evaluator, v any) any {
	switch v := v.(type) {
	case expr:
		known := true
		walk(v.n, func(n node) {
			if c, ok := n.(*callNode); ok && !builtinFuncs[c.name] {
				_, ours := e.lib.Functions[c.name]
				known = known && c.at && ours
			}
		})
		if !known {
			return nil
		}
		return e.eval(v.n, nil)
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = stateDefault(e, x)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			out[k] = stateDefault(e, x)
		}
		return out
	}
	return v
}

// findCycles reports the queries that read each other's results, which can
// never run first (§6.1).
func (p *program) findCycles(l *lowering) {
	waits := make(map[string][]string, len(p.queries))
	for _, q := range p.queries {
		waits[q.name] = q.waits
	}
	done := map[string]bool{}
	var path []string
	var visit func(name string)
	visit = func(name string) {
		path = append(path, name)
		for _, next := range waits[name] {
			if at := slices.Index(path, next); at >= 0 {
				var cycle []string // in the order written
				for _, q := range p.queries {
					if slices.Contains(path[at:], q.name) {
						cycle = append(cycle, q.name)
						p.cyclic[q.name] = true
					}
				}
				l.within(cycle[0], func() {
					l.add("query-cycle", "Query", "", "Queries "+joinNames(cycle)+" read each other's results, so none of them can run first. They do not run", "")
				})
			} else if !done[next] {
				visit(next)
			}
		}
		path = path[:len(path)-1]
		done[name] = true
	}
	for _, q := range p.queries {
		if !done[q.name] {
			visit(q.name)
		}
	}
}

func joinNames(names []string) string { return strings.Join(names, ", ") }
