package openui

import (
	"cmp"
	"maps"
	"slices"
)

// expr is a value that only the running program can work out. It is found in
// the props of a parsed Element, never in a tree to draw.
type expr struct{ n node }

// scope holds the loop variables around an expression.
type scope struct {
	name string
	up   *scope
}

func (s *scope) has(name string) bool {
	for ; s != nil; s = s.up {
		if s.name == name {
			return true
		}
	}
	return false
}

// over returns s with the variables of outer around it.
func (s *scope) over(outer *scope) *scope {
	if s == nil || outer == nil {
		return cmp.Or(s, outer)
	}
	return &scope{s.name, s.up.over(outer)}
}

// lowering resolves the references of a program, checks its calls against the
// library, and works out what does not depend on state or data.
type lowering struct {
	report
	lib        *Library
	exprs      map[string]node // every statement, by name
	unresolved []string
	// outer holds the loop variables around the reference that led to the
	// statement being lowered. OpenUI has it that no other statement knows
	// them, but models write a row's template as its own statement, so a name
	// that nothing else has is looked for here.
	outer    *scope
	borrowed int             // how often that found one
	reached  map[string]bool // the statements that some reference led to

	visiting map[string]bool
	memo     map[memoKey]lowered
	depth    int
	deepest  int // the greatest depth since resolve last looked
	size     int
	cut      bool
}

type memoKey struct {
	name  string
	value bool
}

type lowered struct {
	out          any
	size, height int
}

// enter counts cost more nodes that nest height deep, and returns false past a limit.
func (l *lowering) enter(cost, height int) bool {
	l.size += cost
	l.deepest = max(l.deepest, l.depth+height)
	if l.size > maxNodes {
		l.cutOff("too-large", "The page grew too large to build; the rest is left out", "Use fewer repeated references and smaller lists")
		return false
	}
	if l.depth+height > maxLowerDepth {
		l.tooDeep()
		return false
	}
	return true
}

func (l *lowering) tooDeep() {
	l.cutOff("too-deep", "Nested too deeply; the rest of it is left out", "Name parts as their own statements and keep nesting shallow")
}

func (l *lowering) cutOff(code, message, hint string) {
	if !l.cut {
		l.cut = true
		l.add(code, "", "", message, hint)
	}
}

// within runs fn with problems reported for a statement.
func (l *lowering) within(statement string, fn func()) {
	was := l.statement
	l.statement = statement
	fn()
	l.statement = was
}

// resolve returns what the statement name stands for: a value, or the node of
// an expression. Each is lowered once.
func (l *lowering) resolve(name string, value bool, vars *scope) any {
	target, ok := l.exprs[name]
	if !ok || l.visiting[name] {
		if !value && l.outer.has(name) {
			l.borrowed++
			return refNode(name)
		}
		if _, ok := l.exprs["$"+name]; ok { // models forget the $
			l.unresolved = append(l.unresolved, name)
			if value {
				return expr{stateNode("$" + name)}
			}
			return stateNode("$" + name)
		}
		l.unresolved = append(l.unresolved, name)
		if value {
			return nil
		}
		return missingNode(name)
	}
	l.reached[name] = true
	if c, ok := target.(*callNode); ok && isSource(c.name) {
		n := resultNode{name, c.name == "Mutation"}
		if value {
			return expr{n}
		}
		return n
	}
	key := memoKey{name, value}
	if m, ok := l.memo[key]; ok {
		// A reuse costs what the first did, so that statements that each use
		// another twice can't grow unseen.
		if l.enter(m.size, m.height) {
			return m.out
		}
		if value {
			return nil
		}
		return litNode{}
	}
	var out any
	before, unresolved, borrowed, deepest, outer := l.size, len(l.unresolved), l.borrowed, l.deepest, l.outer
	l.outer = vars.over(outer)
	l.deepest = l.depth
	l.visiting[name] = true
	l.within(name, func() {
		if !value {
			out = l.expr(target, nil)
			if c, ok := out.(*callNode); ok && !c.at {
				named := *c
				named.statement = name
				out = &named
			}
			return
		}
		out = l.value(target)
		if el, ok := out.(*Element); ok && el.Statement != name {
			named := *el
			named.Statement = name
			out = &named
		}
	})
	l.outer = outer
	delete(l.visiting, name)
	if len(l.unresolved) == unresolved && l.borrowed == borrowed && !l.cut {
		l.memo[key] = lowered{out, l.size - before, l.deepest - l.depth}
	}
	l.deepest = max(l.deepest, deepest)
	return out
}

func isNull(n node) bool {
	if _, ok := n.(missingNode); ok {
		return true
	}
	lit, ok := n.(litNode)
	return ok && lit.v == nil
}

// leavesNoHole reports whether a list leaves n out when it comes to nothing
// (§2.3). A null written as such stays.
func leavesNoHole(n node) bool {
	switch n.(type) {
	case refNode, *callNode:
		return true
	}
	return false
}

// expr lowers n for the evaluator.
func (l *lowering) expr(n node, vars *scope) node {
	if !l.enter(1, 1) {
		return litNode{}
	}
	l.depth++
	defer func() { l.depth-- }()
	switch n := n.(type) {
	case tooDeepNode:
		l.tooDeep()
		return litNode{}
	case refNode:
		if vars.has(string(n)) {
			return n
		}
		return l.resolve(string(n), false, vars)
	case listNode:
		out := make(listNode, 0, len(n))
		for _, x := range n {
			if y := l.expr(x, vars); !leavesNoHole(x) || !isNull(y) {
				out = append(out, y)
			}
		}
		return out
	case mapNode:
		out := make(mapNode, len(n))
		for i, e := range n {
			out[i] = mapEntry{e.key, l.expr(e.n, vars)}
		}
		return out
	case *callNode:
		return l.call(n, vars)
	case *binNode:
		return &binNode{n.op, l.expr(n.l, vars), l.expr(n.r, vars)}
	case *unaryNode:
		return &unaryNode{n.op, l.expr(n.x, vars)}
	case *condNode:
		return &condNode{l.expr(n.cond, vars), l.expr(n.yes, vars), l.expr(n.no, vars)}
	case *memberNode:
		return &memberNode{l.expr(n.x, vars), n.name}
	case *indexNode:
		return &indexNode{l.expr(n.x, vars), l.expr(n.i, vars)}
	case *assignNode:
		return &assignNode{n.name, l.expr(n.x, vars)}
	}
	return n
}

// loopVar is the name that the second argument of an @Each declares, or "".
func loopVar(c *callNode) string {
	if c.name != "Each" || len(c.args) < 3 {
		return ""
	}
	switch v := c.args[1].(type) {
	case refNode:
		return string(v)
	case litNode:
		s, _ := v.v.(string)
		return s
	}
	return ""
}

// call lowers a call in an expression.
func (l *lowering) call(c *callNode, vars *scope) node {
	if name := loopVar(c); name != "" {
		return &callNode{name: c.name, at: true, args: []node{
			l.expr(c.args[0], vars), litNode{name}, l.expr(c.args[2], &scope{name, vars}),
		}}
	}
	args := make([]node, len(c.args))
	for i, a := range c.args {
		args[i] = l.expr(a, vars)
	}
	out := &callNode{name: c.name, at: c.at, args: args}
	if isBuiltin(c.name) || isSource(c.name) {
		return out
	}
	params, isAction := l.lib.Actions[c.name]
	if f, ok := l.lib.Functions[c.name]; ok {
		params = f.Params
	} else if !isAction {
		if c.at {
			l.unknownFunc(c.name)
			return litNode{}
		}
		if params, ok = l.lib.Components[c.name]; !ok {
			l.unknownComponent(c.name)
			return out // evaluates to nothing
		}
	}
	values := make([]any, len(args))
	for i, a := range args {
		if v, ok := literalOf(a); ok {
			values[i] = v
		} else {
			values[i] = expr{a}
		}
	}
	l.excess(c.name, len(params), len(args))
	before := l.count
	fitted, ok := l.fit(c.name, params, values)
	if isAction && l.count > before {
		ok = false // an action never runs with a value that the model did not write
	}
	if !ok {
		if isAction {
			return &callNode{name: "Action", at: true}
		}
		return litNode{}
	}
	out.args = make([]node, len(fitted))
	for i, v := range fitted {
		if e, ok := v.(expr); ok {
			out.args[i] = e.n
		} else if v != nil {
			out.args[i] = litNode{v}
		}
	}
	return out
}

func (l *lowering) unknownFunc(name string) {
	l.add("unknown-function", name, "", "Unknown function @"+name+": not a built-in, function or action. The call evaluates to null", "")
}

func (l *lowering) unknownComponent(name string) {
	l.add("unknown-component", name, "", "Unknown component "+name+": not in the library",
		"Available components: "+joinNames(slices.Sorted(maps.Keys(l.lib.Components))))
}

// fit matches args to params (§8.4). The result has an item for each param,
// nil for what was not given. It returns false when a required one is missing
// or not valid.
func (l *lowering) fit(name string, params []Param, args []any) ([]any, bool) {
	out, valid := make([]any, len(params)), true
	for i := range params {
		p := &params[i]
		var v any
		given := i < len(args)
		if given {
			v = args[i]
		}
		if v != nil {
			fitted, ok := l.check(v, &p.Type, name, "/"+p.Name)
			if ok {
				out[i] = fitted
				continue
			}
			valid = valid && (p.Default != nil || !p.Required)
		} else if p.Required && p.Default == nil {
			l.absent(name, "/"+p.Name, given, Signature(name, params))
			valid = false
		}
		out[i] = p.Default
	}
	return out, valid
}

// value lowers n to a value: its components built, its literals plain.
func (l *lowering) value(n node) any {
	if !l.enter(1, 1) {
		return nil
	}
	l.depth++
	defer func() { l.depth-- }()
	switch n := n.(type) {
	case tooDeepNode:
		l.tooDeep()
		return nil
	case litNode:
		return n.v
	case refNode:
		return l.resolve(string(n), true, nil)
	case listNode:
		out := make([]any, 0, len(n))
		for _, x := range n {
			if v := l.value(x); v != nil || !leavesNoHole(x) {
				out = append(out, v)
			}
		}
		return out
	case mapNode:
		out := make(map[string]any, len(n))
		for _, e := range n {
			out[e.key] = l.value(e.n)
		}
		return out
	case *callNode:
		return l.component(n)
	}
	l.size-- // counted again as an expression
	return expr{l.expr(n, nil)}
}

func (l *lowering) component(c *callNode) any {
	if isSource(c.name) {
		l.add("inline-reserved", c.name, "", c.name+"() must be a statement of its own (name = "+c.name+"(…)), not used inline as a value", "")
		return nil
	}
	_, isFunc := l.lib.Functions[c.name]
	_, isAction := l.lib.Actions[c.name]
	params, ok := l.lib.Components[c.name]
	if c.at || isFunc || isAction {
		if n := l.call(c, nil); !isNull(n) {
			return expr{n}
		}
		return nil
	}
	if !ok {
		l.unknownComponent(c.name)
		return nil
	}
	args := make([]any, min(len(c.args), len(params)))
	for i := range args {
		args[i] = l.value(c.args[i])
	}
	l.excess(c.name, len(params), len(c.args))
	fitted, ok := l.fit(c.name, params, args)
	if !ok {
		return nil
	}
	el := &Element{Type: c.name, Props: make(map[string]any, len(fitted))}
	for i, v := range fitted {
		if v != nil {
			el.Props[params[i].Name] = v
			el.dynamic = el.dynamic || isDynamic(v)
		}
	}
	return el
}

// isDynamic reports whether v still holds an expr.
func isDynamic(v any) bool {
	switch v := v.(type) {
	case expr:
		return true
	case *Element:
		return v.dynamic
	case []any:
		return slices.ContainsFunc(v, isDynamic)
	case map[string]any:
		for _, x := range v {
			if isDynamic(x) {
				return true
			}
		}
	}
	return false
}

// literalOf returns the value of n when nothing in it has to be worked out.
func literalOf(n node) (any, bool) {
	switch n := n.(type) {
	case litNode:
		return n.v, true
	case listNode:
		out := make([]any, len(n))
		for i, x := range n {
			v, ok := literalOf(x)
			if !ok {
				return nil, false
			}
			out[i] = v
		}
		return out, true
	case mapNode:
		out := make(map[string]any, len(n))
		for _, e := range n {
			v, ok := literalOf(e.n)
			if !ok {
				return nil, false
			}
			out[e.key] = v
		}
		return out, true
	}
	return nil, false
}
