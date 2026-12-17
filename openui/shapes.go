package openui

import (
	"cmp"
	"maps"
	"slices"
	"strings"
)

// shape is the fields that an object, or each object of a list, may have. The
// one of a value that is neither, or that is empty, has none.
type shape struct {
	fields map[string]bool
	open   bool // it may have others, which can't be told
}

func (s *shape) add(o shape) {
	s.open = s.open || o.open
	if s.fields == nil {
		s.fields = map[string]bool{}
	}
	maps.Copy(s.fields, o.fields)
}

// shapes works out which fields the data of a program has, to find the reads
// of those that it never has, and other uses of data as what it is not. These
// come to null without a word, and leave holes in the page that only show once
// there is data.
type shapes struct {
	lib      *Library
	defaults map[string]any    // of the state
	sets     map[string][]node // what actions set it to
	state    map[string]shape
	visiting map[string]bool
	vars     map[string]shape // the loop variables around a node
	missing  map[string]bool  // the messages
}

// noFields returns a message for each such use in p.
func noFields(p *program, lib *Library) []string {
	s := &shapes{
		lib: lib, defaults: p.state, sets: map[string][]node{}, state: map[string]shape{},
		visiting: map[string]bool{}, vars: map[string]shape{}, missing: map[string]bool{},
	}
	var exprs []node
	eachExpr(p.root, func(n node) { exprs = append(exprs, n) })
	if p.rootExpr != nil {
		exprs = append(exprs, p.rootExpr)
	}
	for _, n := range exprs {
		walk(n, func(n node) {
			if c, ok := n.(*callNode); ok && c.name == "Set" && len(c.args) > 1 {
				if name, ok := c.args[0].(stateNode); ok {
					s.sets[string(name)] = append(s.sets[string(name)], c.args[1])
				}
			}
		})
	}
	for _, n := range exprs {
		s.of(n)
		walk(n, func(n node) {
			if name, ok := n.(stateNode); ok && s.staysEmpty(string(name)) {
				s.missing[string(name)+" starts as an empty list, and nothing ever adds to it"] = true
			}
		})
	}
	return slices.Sorted(maps.Keys(s.missing))
}

// eachExpr calls visit for every expression in the props of a parsed value.
func eachExpr(v any, visit func(node)) {
	switch v := v.(type) {
	case expr:
		visit(v.n)
	case *Element:
		if v != nil {
			for _, name := range slices.Sorted(maps.Keys(v.Props)) {
				eachExpr(v.Props[name], visit)
			}
		}
	case []any:
		for _, x := range v {
			eachExpr(x, visit)
		}
	case map[string]any:
		for _, name := range slices.Sorted(maps.Keys(v)) {
			eachExpr(v[name], visit)
		}
	}
}

func shapeOfData(v any) (s shape) {
	switch v := v.(type) {
	case []any:
		for _, x := range v {
			s.add(shapeOfData(x))
		}
	case map[string]any:
		s.fields = map[string]bool{}
		for name := range v {
			s.fields[name] = true
		}
	case expr:
		s.open = true
	}
	return s
}

func (s *shapes) ofState(name string) shape {
	if known, ok := s.state[name]; ok {
		return known
	}
	if s.visiting[name] {
		return shape{} // what it adds to itself is seen around this
	}
	s.visiting[name] = true
	out := shapeOfData(s.defaults[name])
	vars := s.vars
	for _, n := range s.sets[name] {
		// The variables around the action are not known here. Reads through
		// them are checked where the action is.
		s.vars = map[string]shape{}
		missing := s.missing
		s.missing = map[string]bool{}
		out.add(s.of(n))
		s.missing = missing
	}
	s.vars = vars
	delete(s.visiting, name)
	if len(s.visiting) == 0 {
		s.state[name] = out
	}
	return out
}

// read checks a read of field in what has shape of.
func (s *shapes) read(of shape, field string) {
	if of.open || len(of.fields) == 0 || of.fields[field] || len(s.visiting) > 0 ||
		slices.Contains([]string{"", "id", "length"}, field) || strings.Contains(field, ".") {
		return
	}
	s.missing["Nothing has a field "+field+" here. These objects have "+joinNames(slices.Sorted(maps.Keys(of.fields)))] = true
}

// of returns the shape of what n comes to, and checks the reads in it.
func (s *shapes) of(n node) (out shape) {
	switch n := n.(type) {
	case litNode:
		return shapeOfData(n.v)
	case stateNode:
		return s.ofState(string(n))
	case refNode:
		if v, ok := s.vars[string(n)]; ok {
			return v
		}
		return shape{open: true}
	case listNode:
		for _, x := range n {
			out.add(s.of(x))
		}
		return out
	case mapNode:
		out.fields = map[string]bool{}
		for _, e := range n {
			out.fields[e.key] = true
			s.of(e.n)
		}
		return out
	case *condNode:
		s.of(n.cond)
		out.add(s.of(n.yes))
		out.add(s.of(n.no))
		return out
	case *binNode:
		l, r := s.of(n.l), s.of(n.r)
		if strings.Contains("+-*/%<>=", n.op) {
			s.needsValue(n.l)
			s.needsValue(n.r)
		}
		if n.op == "||" || n.op == "&&" {
			out.add(l)
			out.add(r)
		}
		return out
	case *unaryNode:
		s.of(n.x)
		return out
	case *memberNode:
		of := s.of(n.x)
		s.read(of, n.name)
		return shape{open: true} // what is in the field is not followed
	case *indexNode:
		s.of(n.i)
		out = s.of(n.x)
		if key, ok := n.i.(litNode); ok {
			if name, ok := key.v.(string); ok {
				s.read(out, name)
				return shape{open: true}
			}
		}
		return out
	case *callNode:
		return s.ofCall(n)
	}
	return shape{open: true}
}

// listFuncs are the built-in functions whose first argument is always a list.
var listFuncs = map[string]bool{"Count": true, "First": true, "Last": true, "Filter": true, "Sort": true}

// needsValue checks that n, which something is worked out from, is no component.
func (s *shapes) needsValue(n node) {
	if c, ok := n.(*callNode); ok && !c.at {
		if _, ok := s.lib.Components[c.name]; ok {
			s.missing[cmp.Or(c.statement, c.name)+" is a component on the page, so nothing can be worked out from it. Use the value that it shows"] = true
		}
	}
}

// needsList checks that n, which @name takes as a list, can be one.
func (s *shapes) needsList(name string, n node) {
	what := ""
	switch n := n.(type) {
	case litNode:
		what = scalarName(n.v)
	case stateNode:
		if what = scalarName(s.defaults[string(n)]); what != "" {
			what = string(n) + ", " + what
		}
	case *memberNode:
		if n.name == "length" {
			what = "a number"
		}
	case *callNode:
		if n.at && (n.name == "Count" || n.name == "Sum" || n.name == "Avg") {
			what = "a number"
		}
	}
	if what != "" {
		s.missing["@"+name+" takes a list, and gets "+what] = true
	}
}

// staysEmpty reports whether the list in the state name starts empty and no
// action puts anything in it.
func (s *shapes) staysEmpty(name string) bool {
	list, ok := s.defaults[name].([]any)
	if !ok || len(list) > 0 {
		return false
	}
	var fills func(n node) bool
	fills = func(n node) bool {
		switch n := n.(type) {
		case listNode:
			return len(n) > 0
		case litNode:
			l, ok := n.v.([]any)
			return !ok || len(l) > 0
		case stateNode:
			return string(n) != name
		case *condNode:
			return fills(n.yes) || fills(n.no)
		case *callNode:
			if n.at && len(n.args) > 0 && (n.name == "Filter" || n.name == "Sort" || slices.Equal(s.lib.Functions[n.name].Keeps, []int{0})) {
				return fills(n.args[0])
			}
		}
		return true
	}
	return !slices.ContainsFunc(s.sets[name], fills)
}

// plainKind returns what n surely is, or Any.
func plainKind(n node) Kind {
	switch n := n.(type) {
	case listNode:
		return List
	case mapNode:
		return Object
	case litNode:
		switch n.v.(type) {
		case []any:
			return List
		case string:
			return String
		case float64:
			return Number
		}
	case *binNode:
		if n.op == "+" && (plainKind(n.l) == String || plainKind(n.r) == String) {
			return String
		}
	case *callNode:
		if n.at && n.name == "Each" {
			return List
		}
	}
	return Any
}

// argKinds checks that the arguments of a component are where they belong.
func (s *shapes) argKinds(c *callNode) {
	params := s.lib.Components[c.name]
	for i, a := range c.args[:min(len(c.args), len(params))] {
		p, got := params[i], plainKind(a)
		wrong := false
		switch p.Type.Kind {
		case String:
			wrong = got == List || got == Object
		case List:
			wrong = got == String || got == Number || got == Object
		case Any, Number, Bool, Object, Component, Action:
		}
		if wrong {
			kind := map[Kind]string{List: "a list", Object: "an object", String: "a text", Number: "a number"}[got]
			s.missing["The "+p.Name+" of a "+c.name+" gets "+kind+". Its arguments are "+Signature(c.name, params)] = true
		}
	}
}

func scalarName(v any) string {
	switch v.(type) {
	case string:
		return "a text"
	case float64:
		return "a number"
	case bool:
		return "true or false"
	}
	return ""
}

func (s *shapes) ofCall(c *callNode) (out shape) {
	if name := loopVar(c); name != "" {
		items := s.of(c.args[0])
		was, had := s.vars[name]
		s.vars[name] = items
		out = s.of(c.args[2])
		if delete(s.vars, name); had {
			s.vars[name] = was
		}
		return out
	}
	args := make([]shape, len(c.args))
	for i, a := range c.args {
		args[i] = s.of(a)
	}
	if len(args) == 0 {
		return shape{open: true}
	}
	if !c.at {
		s.argKinds(c)
	}
	if c.name == "Filter" && len(c.args) > 3 {
		op, isLit := c.args[2].(litNode)
		with, isText := c.args[3].(litNode)
		if isLit && isText && op.v == "contains" && with.v == "" {
			s.missing["Every text contains \"\", so this @Filter keeps all. For those that are not empty, use \"!=\""] = true
		}
	}
	f, ours := s.lib.Functions[c.name]
	if c.at && (ours || builtinFuncs[c.name]) {
		for _, a := range c.args {
			s.needsValue(a)
		}
		if listFuncs[c.name] || ours && len(f.Params) > 0 && f.Params[0].Type.Kind == List {
			s.needsList(c.name, c.args[0])
		}
	}
	switch {
	case !c.at || builtinActions[c.name]:
		return shape{open: true}
	case c.name == "Filter", c.name == "Sort":
		if len(c.args) > 1 {
			if field, ok := c.args[1].(litNode); ok {
				if name, ok := field.v.(string); ok {
					s.read(args[0], name)
				}
			}
		}
		return args[0]
	case c.name == "First", c.name == "Last":
		return args[0]
	case builtinFuncs[c.name]:
		return shape{}
	}
	if keeps := s.lib.Functions[c.name].Keeps; keeps != nil {
		for _, i := range keeps {
			if i < len(args) {
				out.add(args[i])
			}
		}
		return out
	}
	return shape{open: true}
}
