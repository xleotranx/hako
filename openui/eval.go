package openui

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
)

// env holds the values of the loop variables around an expression.
type env struct {
	name string
	v    any
	up   *env
}

// evaluator works out the expressions of a program, for one tree or action.
type evaluator struct {
	lib    *Library
	state  func(name string) any
	result func(n resultNode) any

	steps    int
	problems []Problem
	// The prop being worked out, for problems.
	component, statement, prop string
}

func (e *evaluator) report(code, message, hint string) {
	p := Problem{Source: "runtime", Code: code, Statement: e.statement, Component: e.component, Message: message, Hint: hint}
	if e.prop != "" {
		p.Path = "/" + e.prop
	}
	if len(e.problems) < maxProblems && !slices.Contains(e.problems, p) {
		e.problems = append(e.problems, p)
	}
}

// spend counts n steps of work, and returns false past the limit.
func (e *evaluator) spend(n int) bool {
	if e.spent() {
		return false
	}
	if e.steps += n; e.spent() {
		e.report("too-large", "The page took too long to work out; the rest is left out", "Use smaller lists, and fewer nested @Each")
	}
	return !e.spent()
}

func (e *evaluator) spent() bool { return e.steps >= maxSteps }

// text is text, its length counted as work.
func (e *evaluator) text(v any) string {
	s := text(v)
	e.spend(len(s) / 16)
	return s
}

// equal is ==. Two lists or objects are never equal: JavaScript compares their
// identity, and values here have none.
func (e *evaluator) equal(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if !isScalar(a) {
		if !isScalar(b) {
			return false
		}
		a = e.text(a)
	} else if !isScalar(b) {
		b = e.text(b)
	}
	return looseEqual(a, b)
}

func (e *evaluator) eval(n node, vars *env) any {
	if !e.spend(1) {
		return nil
	}
	switch n := n.(type) {
	case litNode:
		return n.v
	case stateNode:
		return e.state(string(n))
	case *assignNode:
		return e.state(n.name)
	case refNode:
		for v := vars; v != nil; v = v.up {
			if v.name == string(n) {
				return v.v
			}
		}
	case resultNode:
		if e.result != nil {
			return e.result(n)
		}
	case listNode:
		out := make([]any, len(n))
		for i, x := range n {
			out[i] = e.eval(x, vars)
		}
		return out
	case mapNode:
		out := make(map[string]any, len(n))
		for _, x := range n {
			out[x.key] = e.eval(x.n, vars)
		}
		return out
	case *callNode:
		return e.call(n, vars)
	case *binNode:
		l := e.eval(n.l, vars)
		if n.op == "&&" && !truthy(l) || n.op == "||" && truthy(l) {
			return l
		}
		return e.binary(n.op, l, e.eval(n.r, vars))
	case *unaryNode:
		x := e.eval(n.x, vars)
		if n.op == "!" {
			return !truthy(x)
		}
		return -toNumber(x)
	case *condNode:
		if truthy(e.eval(n.cond, vars)) {
			return e.eval(n.yes, vars)
		}
		return e.eval(n.no, vars)
	case *memberNode:
		x := e.eval(n.x, vars)
		if list, ok := x.([]any); ok && !e.spend(len(list)/8) {
			return nil
		}
		return member(x, n.name)
	case *indexNode:
		return index(e.eval(n.x, vars), e.eval(n.i, vars))
	}
	return nil
}

func (e *evaluator) binary(op string, l, r any) any {
	switch op {
	case "&&", "||":
		return r
	case "==":
		return e.equal(l, r)
	case "!=":
		return !e.equal(l, r)
	}
	if op == "+" {
		_, ls := l.(string)
		_, rs := r.(string)
		if ls || rs {
			a, b := e.text(l), e.text(r)
			if len(a)+len(b) > maxString {
				e.report("too-large", "A text grew too long; the rest of it is left out", "")
				return a
			}
			return a + b
		}
	}
	x, y := toNumber(l), toNumber(r)
	switch op {
	case "+":
		return x + y
	case "-":
		return x - y
	case "*":
		return x * y
	case "/":
		if y == 0 {
			return 0.0
		}
		return x / y
	case "%":
		if y == 0 {
			return 0.0
		}
		return math.Mod(x, y)
	case ">":
		return x > y
	case "<":
		return x < y
	case ">=":
		return x >= y
	case "<=":
		return x <= y
	}
	return nil
}

// property reads v.name of one value, nil when it has none.
func property(v any, name string) any {
	switch v := v.(type) {
	case map[string]any:
		return v[name]
	case []any:
		if name == "length" {
			return float64(len(v))
		}
		if i, err := strconv.Atoi(name); err == nil && i >= 0 && i < len(v) {
			return v[i]
		}
	case string:
		if name == "length" {
			return float64(stringLength(v))
		}
		if i, err := strconv.Atoi(name); err == nil {
			if s, ok := unitAt(v, i); ok {
				return s
			}
		}
	}
	return nil
}

// member is v.name. On a list, it plucks the field of every element (§3.3).
func member(v any, name string) any {
	list, ok := v.([]any)
	if !ok || name == "length" {
		return property(v, name)
	}
	out := make([]any, len(list))
	for i, x := range list {
		out[i] = property(x, name)
	}
	return out
}

// index is v[i].
func index(v, i any) any {
	if i == nil {
		return nil
	}
	if list, ok := v.([]any); ok {
		if f := toNumber(i); f >= 0 && f < float64(len(list)) && f == math.Trunc(f) {
			return list[int(f)]
		}
		return nil
	}
	return property(v, toString(i))
}

func (e *evaluator) call(c *callNode, vars *env) any {
	switch {
	case c.name == "Each":
		return e.each(c, vars)
	case builtinFuncs[c.name]:
		args := make([]any, max(len(c.args), 4))
		for i, a := range c.args {
			args[i] = e.eval(a, vars)
		}
		return e.builtin(c.name, args)
	case builtinActions[c.name]:
		return &Plan{e.actions(c, vars)}
	}
	if f, ok := e.lib.Functions[c.name]; ok {
		args, _ := e.args(c, f.Params, vars)
		if args == nil {
			return nil
		}
		return e.function(c.name, &f, args)
	}
	if params, ok := e.lib.Actions[c.name]; ok {
		args, clean := e.args(c, params, vars)
		if !clean {
			return &Plan{} // never run with a value the model did not write
		}
		return &Plan{[]step{{kind: stepCustom, name: c.name, params: args}}}
	}
	params, ok := e.lib.Components[c.name]
	if !ok {
		return nil
	}
	el := &Element{Type: c.name, Statement: c.statement, Props: make(map[string]any, len(params))}
	for i, a := range c.args {
		if a == nil || i >= len(params) {
			continue
		}
		if v := e.propValue(a, &params[i], vars); v != nil {
			el.Props[params[i].Name] = v
		}
	}
	return el
}

func (e *evaluator) propValue(n node, p *Param, vars *env) any {
	if p.Bindable {
		switch n := n.(type) {
		case stateNode:
			return Binding(n)
		case *assignNode:
			return Binding(n.name)
		}
	}
	return e.eval(n, vars)
}

// each is @Each(list, name, template).
func (e *evaluator) each(c *callNode, vars *env) any {
	name := loopVar(c)
	if name == "" {
		return []any{}
	}
	list, _ := e.eval(c.args[0], vars).([]any)
	out := make([]any, 0, len(list))
	for _, item := range list {
		if e.spent() {
			break
		}
		out = append(out, e.eval(c.args[2], &env{name, item, vars}))
	}
	return out
}

// args works out the arguments of a library function or action, by name: nil
// when a required one is missing or not valid (§3.6). clean tells that nothing
// was wrong with any.
func (e *evaluator) args(c *callNode, params []Param, vars *env) (out map[string]any, clean bool) {
	out, clean = make(map[string]any, len(params)), true
	for i := range params {
		p := &params[i]
		var v any
		if i < len(c.args) && c.args[i] != nil {
			v = e.eval(c.args[i], vars)
		}
		if v != nil {
			var ok bool
			v, ok = e.check(v, &p.Type, c.name, "/"+p.Name)
			clean = clean && ok
		}
		if v == nil {
			v = p.Default
		}
		if v != nil {
			out[p.Name] = v
		} else if p.Required {
			return nil, false
		}
	}
	return out, clean
}

// check fits v to t. It reports what is wrong, and returns whether nothing was.
func (e *evaluator) check(v any, t *Type, name, path string) (any, bool) {
	var r report
	v, _ = r.check(v, t, name, path)
	for _, p := range r.problems {
		e.report("runtime-error", "@"+name+": "+p.Message, "")
	}
	return v, r.count == 0
}

func (e *evaluator) function(name string, f *Func, args map[string]any) (out any) {
	defer func() {
		if r := recover(); r != nil {
			e.report("runtime-error", fmt.Sprintf("@%s failed: %v", name, r), "")
			out = nil
		}
	}()
	v, err := f.Call(args)
	if err == nil {
		v, err = data(v)
	}
	if err != nil {
		e.report("runtime-error", "@"+name+" failed: "+err.Error(), "")
		return nil
	}
	if f.Returns != nil {
		v, _ = e.check(v, f.Returns, name, "/returns")
	}
	return v
}

// actions returns the steps of a built-in action: none when it is not valid.
func (e *evaluator) actions(c *callNode, vars *env) []step {
	arg := func(i int) any {
		if i < len(c.args) {
			return e.eval(c.args[i], vars)
		}
		return nil
	}
	switch c.name {
	case "Action":
		var out []step
		list, ok := arg(0).([]any)
		if !ok {
			list = []any{arg(0)}
		}
		for _, v := range list {
			if p, ok := v.(*Plan); ok {
				out = append(out, p.steps...)
			}
			if len(out) > maxPlan {
				e.report("too-large", "An action has too many steps; the rest are left out", "")
				return out[:maxPlan]
			}
		}
		return out
	case "ToAssistant":
		return []step{{kind: stepAssistant, text: text(arg(0)), context: arg(1)}}
	case "OpenUrl":
		return []step{{kind: stepOpenURL, text: text(arg(0))}}
	case "Run":
		if len(c.args) > 0 {
			if r, ok := c.args[0].(resultNode); ok {
				return []step{{kind: stepRun, name: r.name}}
			}
		}
	case "Set":
		if len(c.args) > 1 {
			if s, ok := c.args[0].(stateNode); ok {
				return []step{{kind: stepSet, name: string(s), value: c.args[1], env: vars}}
			}
		}
	case "Reset":
		var names []string
		for _, a := range c.args {
			if s, ok := a.(stateNode); ok {
				names = append(names, string(s))
			}
		}
		if len(names) > 0 {
			return []step{{kind: stepReset, names: names}}
		}
	}
	return nil
}

// tree works out the props of a parsed element, and of the elements in it.
func (e *evaluator) tree(el *Element) *Element {
	if !el.dynamic || !e.spend(1) {
		return el
	}
	params := e.lib.Components[el.Type]
	out := &Element{Type: el.Type, Statement: el.Statement, Props: make(map[string]any, len(el.Props))}
	component, statement, prop := e.component, e.statement, e.prop
	for i := range params {
		p := &params[i]
		v := el.Props[p.Name]
		if v == nil {
			continue
		}
		e.component, e.statement, e.prop = el.Type, el.Statement, p.Name
		if v = e.fill(v, p); v != nil {
			out.Props[p.Name] = v
		}
	}
	e.component, e.statement, e.prop = component, statement, prop
	return out
}

func (e *evaluator) fill(v any, p *Param) any {
	if !isDynamic(v) {
		return v
	}
	switch v := v.(type) {
	case expr:
		return e.propValue(v.n, p, nil)
	case *Element:
		return e.tree(v)
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = e.fill(x, p)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			out[k] = e.fill(x, p)
		}
		return out
	}
	return v
}

// root works out the tree of p, or returns nil when there is nothing to draw.
func (e *evaluator) root(p *program) *Element {
	if p.root != nil {
		return e.tree(p.root)
	}
	if p.rootExpr == nil {
		return nil
	}
	e.statement = "root"
	el, ok := e.eval(p.rootExpr, nil).(*Element)
	if !ok {
		e.report("no-root", "root does not evaluate to a component", "")
		return nil
	}
	if el.Statement == "" {
		el.Statement = "root"
	}
	return el
}

// data copies v into plain data, as JSON holds it, so that what a program and
// its host give each other is shared by neither. Components, actions and
// numbers that JSON has none of become nil.
func data(v any) (any, error) {
	left := maxValue
	return copyData(v, &left, 0)
}

func copyData(v any, left *int, depth int) (any, error) {
	if *left--; *left < 0 || depth > maxLowerDepth {
		return nil, fmt.Errorf("more than %d values, or nested too deeply", maxValue)
	}
	switch v := v.(type) {
	case nil, bool, string:
		return v, nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, nil
		}
		return v, nil
	case int:
		return float64(v), nil
	case int64:
		return float64(v), nil
	case Binding, *Plan, *Element, expr:
		return nil, nil
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			var err error
			if out[i], err = copyData(x, left, depth+1); err != nil {
				return nil, err
			}
		}
		return out, nil
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			var err error
			if out[k], err = copyData(x, left, depth+1); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return copyData(out, left, depth)
}
