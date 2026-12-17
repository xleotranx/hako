package openui

import (
	"fmt"
	"strconv"
	"strings"
)

// Kind is what a Type holds.
type Kind int

// The kinds of a Type.
const (
	Any Kind = iota
	String
	Number
	Bool
	List
	Object
	Component // one component, of any type
	Action
)

// Type is what a prop or an argument takes.
type Type struct {
	Kind   Kind
	Enum   []any    // the strings or numbers allowed, nil for all
	Elem   *Type    // of a List, nil for any
	Fields []Param  // of an Object, nil for any
	Of     []string // of a Component: those meant to go there, told to the model
}

// Param is a prop, an argument or a field. Arguments are given by position, in
// the order of their Params.
type Param struct {
	Name     string
	Type     Type
	Required bool
	Default  any  // for an argument not given, or not valid
	Bindable bool // given a $variable, it is a Binding
	// Alone tells that a $variable bound here does something even if nothing
	// else uses it, as the component itself shows what it is.
	Alone bool
}

// Func is a function a program can call as @Name(args), besides the built-in ones.
type Func struct {
	Params  []Param
	Returns *Type // nil for any
	// Keeps numbers the arguments whose items or fields make up the list that
	// it returns, so that reads of fields that these lack can be found.
	Keeps []int
	// Call must be pure and quick: it runs as the tree is worked out. It may
	// return anything that encodes as JSON. Any error is reported as a Problem.
	Call func(args map[string]any) (any, error)
}

// Library is what a program can use. Don't change it once a program uses it.
type Library struct {
	// Root is the component of a program without a root statement, or "".
	Root       string
	Components map[string][]Param
	Functions  map[string]Func
	// Actions are the host's, such as @Insert(table, row). They reach it as an Event.
	Actions map[string][]Param
}

var builtinFuncs = map[string]bool{
	"Count": true, "First": true, "Last": true, "Sum": true, "Avg": true, "Min": true, "Max": true,
	"Filter": true, "Sort": true, "Round": true, "Abs": true, "Floor": true, "Ceil": true, "Each": true,
}

var builtinActions = map[string]bool{
	"Set": true, "Reset": true, "Run": true, "ToAssistant": true, "OpenUrl": true, "Action": true,
}

func isBuiltin(name string) bool { return builtinFuncs[name] || builtinActions[name] }

// isSource reports whether name is a statement form: Query or Mutation.
func isSource(name string) bool { return name == "Query" || name == "Mutation" }

// Check reports a name that the language reserves or that l uses twice (§1.3).
func (l *Library) Check() error {
	seen := map[string]string{}
	add := func(kind, name string) error {
		if isBuiltin(name) || isSource(name) {
			return fmt.Errorf("openui: %s %s has a reserved name", kind, name)
		}
		if other := seen[name]; other != "" {
			return fmt.Errorf("openui: %s is both a %s and a %s", name, other, kind)
		}
		seen[name] = kind
		return nil
	}
	for name := range l.Components {
		if c := name[:min(1, len(name))]; c < "A" || c > "Z" {
			return fmt.Errorf("openui: component %q must start with an uppercase letter", name)
		}
		if err := add("component", name); err != nil {
			return err
		}
	}
	for name := range l.Functions {
		if err := add("function", name); err != nil {
			return err
		}
	}
	for name := range l.Actions {
		if err := add("action", name); err != nil {
			return err
		}
	}
	if _, ok := l.Components[l.Root]; l.Root != "" && !ok {
		return fmt.Errorf("openui: root component %s is not in the library", l.Root)
	}
	return nil
}

// Signature writes a component, function or action as the model is told of it:
// Name(a: string, b?: "x" | "y").
func Signature(name string, params []Param) string {
	parts := make([]string, len(params))
	for i, p := range params {
		mark := "?"
		if p.Required {
			mark = ""
		}
		t := p.Type.String()
		if p.Bindable {
			t = "$binding<" + t + ">"
		}
		parts[i] = p.Name + mark + ": " + t
	}
	return name + "(" + strings.Join(parts, ", ") + ")"
}

// String writes t as in a Signature.
func (t Type) String() string {
	if t.Enum != nil {
		parts := make([]string, len(t.Enum))
		for i, v := range t.Enum {
			if s, ok := v.(string); ok {
				parts[i] = strconv.Quote(s)
			} else {
				parts[i] = toString(v)
			}
		}
		return strings.Join(parts, " | ")
	}
	switch t.Kind {
	case String:
		return "string"
	case Number:
		return "number"
	case Bool:
		return "boolean"
	case List:
		if t.Elem == nil {
			return "any[]"
		}
		s := t.Elem.String()
		if strings.Contains(s, " | ") {
			s = "(" + s + ")"
		}
		return s + "[]"
	case Object:
		if t.Fields == nil {
			return "object"
		}
		s := Signature("", t.Fields)
		return "{" + s[1:len(s)-1] + "}"
	case Component:
		if len(t.Of) > 0 {
			return strings.Join(t.Of, " | ")
		}
		return "Component"
	case Action:
		return "Action"
	case Any:
	}
	return "any"
}
