package openui

import (
	"slices"
	"strings"
)

// node is an expression (§1.5): one of the types below.
type node any

type (
	litNode struct{ v any } // a string, number, boolean, null, or worked-out value
	refNode string          // a statement or a loop variable, by name
	// stateNode is a $name.
	stateNode string
	// resultNode is the result of a query or a mutation, by statement.
	resultNode struct {
		name     string
		mutation bool
	}
	// missingNode is a reference that did not resolve.
	missingNode string
	listNode    []node
	mapNode     []mapEntry
	mapEntry    struct {
		key string
		n   node
	}
	// callNode calls a component, or with at a function or an action. A nil
	// arg was left out.
	callNode struct {
		name      string
		at        bool
		args      []node
		statement string // what the call was written as, once lowered
	}
	binNode struct {
		op   string
		l, r node
	}
	unaryNode struct {
		op string
		x  node
	}
	condNode   struct{ cond, yes, no node }
	memberNode struct {
		x    node
		name string
	}
	indexNode struct{ x, i node }
	// assignNode is $name = x inside an expression.
	assignNode struct {
		name string
		x    node
	}
	// tooDeepNode stands for what maxExprDepth cut off.
	tooDeepNode struct{}
)

// walk calls visit for n and every node in it.
func walk(n node, visit func(node)) {
	visit(n)
	switch n := n.(type) {
	case listNode:
		for _, x := range n {
			walk(x, visit)
		}
	case mapNode:
		for _, e := range n {
			walk(e.n, visit)
		}
	case *callNode:
		for _, x := range n.args {
			walk(x, visit)
		}
	case *binNode:
		walk(n.l, visit)
		walk(n.r, visit)
	case *unaryNode:
		walk(n.x, visit)
	case *condNode:
		walk(n.cond, visit)
		walk(n.yes, visit)
		walk(n.no, visit)
	case *memberNode:
		walk(n.x, visit)
	case *indexNode:
		walk(n.x, visit)
		walk(n.i, visit)
	case *assignNode:
		walk(n.x, visit)
	}
}

// statement is "name = expr" as written. A state's name has its "$".
type statement struct {
	name       string
	expr       node
	start, end int      // in the source
	calls      []string // the statements that it calls as if they were functions
	unclosed   bool     // it lacks a closing bracket, or the rest of a condition
}

// split returns the statements in src. A line of another shape is skipped (§1.4).
func split(src string) []statement { return splitLines(src, func(string) {}) }

// splitLines is split, which gives each line that it skips to skip.
func splitLines(src string, skip func(line string)) []statement {
	toks := tokenize(src)
	var out []statement
	skipLine := func(i int) int {
		line, _, _ := strings.Cut(src[toks[i].start:], "\n")
		skip(line)
		for toks[i].kind != tokNewline && toks[i].kind != tokEOF {
			i++
		}
		return i
	}
	for i := 0; toks[i].kind != tokEOF; {
		head := toks[i]
		switch head.kind {
		case tokNewline:
			i++
			continue
		case tokIdent, tokType, tokState:
		case tokEOF, tokOp, tokString, tokNumber, tokAt, tokWord:
			i = skipLine(i)
			continue
		}
		if !toks[i+1].is("=") {
			i = skipLine(i)
			continue
		}
		i += 2
		var expr []token
		depth, ternary, unclosed := 0, 0, false
		for ; toks[i].kind != tokEOF; i++ {
			t := toks[i]
			if t.kind == tokNewline {
				if depth > 0 || ternary > 0 {
					if !startsLine(toks[i+1:]) {
						continue
					}
					// A bracket was left open. It must not swallow the rest.
					unclosed = true
					break
				}
				next := i
				for toks[next].kind == tokNewline {
					next++
				}
				if toks[next].is("?") {
					continue
				}
				break
			}
			if t.kind == tokOp {
				switch {
				case strings.Contains("([{", t.text):
					depth++
				case strings.Contains(")]}", t.text):
					depth = max(depth-1, 0)
				case t.text == "?" && depth == 0:
					ternary++
				case t.text == ":" && depth == 0:
					ternary = max(ternary-1, 0)
				}
			}
			expr = append(expr, t)
		}
		if len(expr) > 0 {
			p := parser{toks: append(expr, token{kind: tokEOF})}
			x := p.expr(0)
			out = append(out, statement{name: head.text, expr: x, start: head.start, end: toks[i].start, calls: p.calls, unclosed: unclosed})
		}
	}
	return out
}

// startsLine reports whether toks, at the start of a line, start a statement.
// Inside of an expression $name = x may come there too, so it doesn't count.
func startsLine(toks []token) bool {
	return len(toks) > 1 && (toks[0].kind == tokIdent || toks[0].kind == tokType) && toks[1].is("=")
}

// How tightly operators bind (§1.5).
var precedence = map[string]int{
	"?": 1, "||": 2, "&&": 3, "==": 4, "!=": 4, ">": 5, "<": 5, ">=": 5, "<=": 5,
	"+": 6, "-": 6, "*": 7, "/": 7, "%": 7, ".": precMember, "[": precMember,
}

const (
	precUnary  = 8
	precMember = 9
)

type parser struct {
	toks  []token // ends with tokEOF
	calls []string
	pos   int
	depth int
}

func (p *parser) cur() token { return p.toks[p.pos] }

// next returns the current token and moves past it.
func (p *parser) next() token {
	t := p.toks[p.pos]
	if t.kind != tokEOF {
		p.pos++
	}
	return t
}

func (p *parser) eat(op string) bool {
	if p.cur().is(op) {
		p.pos++
		return true
	}
	return false
}

// cut gives up on the rest of the statement.
func (p *parser) cut() node {
	p.pos = len(p.toks) - 1
	return tooDeepNode{}
}

// expr parses an expression of operators that bind tighter than lo.
func (p *parser) expr(lo int) node {
	if p.depth >= maxExprDepth {
		return p.cut()
	}
	p.depth++
	defer func() { p.depth-- }()
	left := p.operand()
	for chain := 1; ; chain++ {
		t := p.cur()
		prec := precedence[t.text]
		if t.kind != tokOp || prec <= lo {
			return left
		}
		if p.depth+chain >= maxExprDepth {
			return p.cut()
		}
		p.pos++
		switch t.text {
		case "?":
			yes := p.expr(0)
			p.eat(":")
			left = &condNode{left, yes, p.expr(0)}
		case ".":
			left = &memberNode{left, p.key()}
		case "[":
			left = &indexNode{left, p.expr(0)}
			p.eat("]")
		default:
			left = &binNode{t.text, left, p.expr(prec)}
		}
	}
}

// key reads a field name.
func (p *parser) key() string {
	switch t := p.next(); t.kind {
	case tokIdent, tokType, tokString:
		return t.text
	case tokNumber:
		return numberToString(t.num)
	case tokState:
		return t.text[1:]
	case tokEOF, tokNewline, tokOp, tokAt, tokWord:
	}
	return "?"
}

// list reads expressions up to closer. Commas are optional.
func (p *parser) list(closer string) []node {
	out := []node{}
	for p.cur().kind != tokEOF && !p.eat(closer) {
		out = append(out, p.expr(0))
		p.eat(",")
	}
	return out
}

// calledAt reports whether a bracket follows t at once, as in a call.
func (p *parser) calledAt(t token) bool {
	return p.cur().is("(") && p.cur().start == t.start+len(t.text)
}

func (p *parser) operand() node {
	t := p.next()
	switch t.kind {
	case tokString:
		return litNode{t.text}
	case tokNumber:
		return litNode{t.num}
	case tokWord:
		if t.text == "null" {
			return litNode{}
		}
		return litNode{t.text == "true"}
	case tokState:
		if p.eat("=") {
			return &assignNode{t.text, p.expr(0)}
		}
		if name := t.text[1:]; p.calledAt(t) && name[:1] != strings.ToLower(name[:1]) {
			p.pos++ // models write $Append( for @Append(
			return &callNode{name: name, at: true, args: p.list(")")}
		}
		return stateNode(t.text)
	case tokIdent:
		if p.calledAt(t) {
			// A statement takes no arguments. Those that name loop variables
			// do no harm, as a row's template may read these anyway.
			p.pos++
			if slices.ContainsFunc(p.list(")"), func(a node) bool { _, ok := a.(refNode); return !ok }) {
				p.calls = append(p.calls, t.text)
			}
		}
		return refNode(t.text)
	case tokType:
		// A built-in needs its "@"; only Action goes without.
		if p.cur().is("(") && (t.text == "Action" || !isBuiltin(t.text)) {
			p.pos++
			return &callNode{name: t.text, at: t.text == "Action", args: p.list(")")}
		}
		return refNode(t.text)
	case tokAt:
		if p.eat("(") {
			return &callNode{name: t.text, at: true, args: p.list(")")}
		}
		return refNode(t.text)
	case tokOp:
		switch t.text {
		case "[":
			return listNode(p.list("]"))
		case "{":
			m := mapNode{}
			for p.cur().kind != tokEOF && !p.eat("}") {
				key := p.key()
				p.eat(":")
				m = append(m, mapEntry{key, p.expr(0)})
				p.eat(",")
			}
			return m
		case "(":
			x := p.expr(0)
			p.eat(")")
			return x
		case "!", "-":
			return &unaryNode{t.text, p.expr(precUnary)}
		}
	case tokEOF, tokNewline:
	}
	return litNode{}
}
