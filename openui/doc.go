// Package openui reads and runs OpenUI Lang 1.1, the small language a model
// writes to describe an app: its components, state, data and actions. It draws
// nothing and calls nothing. A Runtime turns a program into a tree of plain
// components for a renderer, and returns what the host has to do: fetch a tool,
// handle an event.
//
// The language is specified at https://github.com/thesysdev/openui (spec/language.md),
// and "§" in comments names its sections. The rules follow that project's
// @openuidev/lang-core and the Rust port github.com/wenod/openui-lang, under
// the adjacent LICENSE, and are held to its conformance fixtures
// (testdata/openui-1.0). Stored-message marker lines ("]]>openui:") are the one
// part left out: Hako stores programs as they are.
//
// Programs come from a model, so nothing in one may panic, hang or exhaust
// memory: see the limits below.
package openui

import "time"

// Limits on one program. Past one, the rest is left out and reported.
const (
	maxSource     = 256 << 10 // bytes of source
	maxExprDepth  = 200       // brackets and operators in one expression
	maxLowerDepth = 200       // nesting, references followed
	maxNodes      = 100_000   // nodes, each use of a reference counted
	maxSteps      = 500_000   // evaluation steps for one tree, and for one step of an action
	maxString     = 1 << 20   // bytes of one computed string
	maxValue      = 200_000   // values in one piece of state or tool data
	maxSources    = 100       // queries and mutations
	maxPlan       = 100       // steps of one action
	maxProblems   = 50        // reported from one parse, and from one evaluation
)

// minRefresh is the shortest time between two runs of a query's refresh.
const minRefresh = time.Second

// Values are what expressions give and props hold: nil, bool, float64, string,
// []any, map[string]any, *Element, *Plan and Binding. They are shared, never
// changed in place.

// Element is a component of the tree to draw.
type Element struct {
	Type string
	// Props holds the props that were given, by name. A value that depends on
	// data is not checked against its type, so read props defensively. A list
	// of components may hold lists of them, from an @Each among others.
	Props map[string]any
	// Statement names the statement that the component was written as, or "".
	Statement string

	dynamic bool // some prop still holds an expr
}

// Binding is the value of a bindable prop given a $variable: show
// Runtime.State(name) and pass what the user enters to Runtime.Write.
type Binding string

// Plan is the value of an action prop, for Runtime.Act.
type Plan struct{ steps []step }

type stepKind int

const (
	stepRun stepKind = iota
	stepSet
	stepReset
	stepAssistant
	stepOpenURL
	stepCustom
)

type step struct {
	kind    stepKind
	name    string         // the statement, state, or custom action
	names   []string       // the states of a reset
	text    string         // the message or the URL
	context any            // of a message to the assistant
	params  map[string]any // of a custom action
	value   node           // what a set writes, worked out when it runs
	env     *env           // the loop variables around value
}

// Problem is something wrong in a program, worded for the model that wrote it (§8.3).
type Problem struct {
	Source    string `json:"source"` // "parser", "runtime", "query" or "mutation"
	Code      string `json:"code"`
	Statement string `json:"statementId,omitempty"`
	Component string `json:"component,omitempty"`
	Path      string `json:"path,omitempty"`
	Message   string `json:"message"`
	Hint      string `json:"hint,omitempty"`
	Tool      string `json:"toolName,omitempty"`
	Severity  string `json:"severity,omitempty"` // "warning" when the page still renders
}

// String is the problem on one line.
func (p Problem) String() string {
	s := "[" + p.Code + "] "
	if p.Statement != "" {
		s = p.Statement + ": " + s
	}
	s += p.Message
	if p.Hint != "" {
		s += " (" + p.Hint + ")"
	}
	return s
}
