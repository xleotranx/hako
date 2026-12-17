package openui

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The conformance fixtures of OpenUI Lang. testdata/openui-1.0/README.md has
// their format and how to compare.
const fixtures = "testdata/openui-1.0"

type object = map[string]any

// fields is a JSON object in the order written.
type fields []struct {
	name  string
	value json.RawMessage
}

func (f *fields) UnmarshalJSON(b []byte) error {
	dec := json.NewDecoder(strings.NewReader(string(b)))
	if _, err := dec.Token(); err != nil {
		return err
	}
	for dec.More() {
		name, err := dec.Token()
		if err != nil {
			return err
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return err
		}
		*f = append(*f, struct {
			name  string
			value json.RawMessage
		}{name.(string), value})
	}
	return nil
}

func readJSON(t testing.TB, path string, v any) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

// testLibrary reads the library that the fixtures use.
func testLibrary(t testing.TB) *Library {
	t.Helper()
	type schema struct {
		Type       string
		Enum       []any
		Ref        string `json:"$ref"`
		Items      *json.RawMessage
		Properties fields
		Required   []string
		AnyOf      []json.RawMessage
	}
	var file struct {
		Root   string
		Schema struct {
			Properties map[string]any
			Defs       map[string]json.RawMessage `json:"$defs"`
			Functions  map[string]struct{ Params json.RawMessage }
			Actions    map[string]struct{ Params json.RawMessage }
		}
	}
	readJSON(t, fixtures+"/library.json", &file)

	var typeOf func(raw json.RawMessage) Type
	params := func(raw json.RawMessage) []Param {
		var s schema
		if err := json.Unmarshal(raw, &s); err != nil {
			t.Fatal(err)
		}
		out := []Param{}
		for _, f := range s.Properties {
			out = append(out, Param{Name: f.name, Type: typeOf(f.value), Required: slices.Contains(s.Required, f.name)})
		}
		return out
	}
	typeOf = func(raw json.RawMessage) Type {
		var s schema
		if err := json.Unmarshal(raw, &s); err != nil {
			t.Fatal(err)
		}
		if name, ok := strings.CutPrefix(s.Ref, "#/$defs/"); ok {
			if _, ok := file.Schema.Properties[name]; ok {
				return Type{Kind: Component, Of: []string{name}}
			}
			return Type{Kind: Action}
		}
		if s.AnyOf != nil {
			return Type{Kind: typeOf(s.AnyOf[0]).Kind}
		}
		switch s.Type {
		case "string":
			return Type{Kind: String, Enum: s.Enum}
		case "number":
			return Type{Kind: Number}
		case "boolean":
			return Type{Kind: Bool}
		case "array":
			if s.Items == nil {
				return Type{Kind: List}
			}
			elem := typeOf(*s.Items)
			return Type{Kind: List, Elem: &elem}
		case "object":
			return Type{Kind: Object, Fields: params(raw)}
		}
		return Type{}
	}
	lib := &Library{
		Root: file.Root, Components: map[string][]Param{},
		Functions: map[string]Func{}, Actions: map[string][]Param{},
	}
	for name := range file.Schema.Properties {
		lib.Components[name] = params(file.Schema.Defs[name])
	}
	for _, name := range []string{"Input", "Select"} {
		i := slices.IndexFunc(lib.Components[name], func(p Param) bool { return p.Name == "value" })
		lib.Components[name][i].Bindable = true
	}
	for name, f := range file.Schema.Functions {
		lib.Functions[name] = Func{Params: params(f.Params), Call: func(args map[string]any) (any, error) {
			return strings.ToUpper(args["text"].(string)), nil
		}}
	}
	for name, a := range file.Schema.Actions {
		lib.Actions[name] = params(a.Params)
	}
	if err := lib.Check(); err != nil {
		t.Fatal(err)
	}
	return lib
}

// summarize writes a value as the fixtures do.
func summarize(r *Runtime, v any) any {
	switch v := v.(type) {
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = summarize(r, x)
		}
		return out
	case map[string]any:
		out := object{}
		for k, x := range v {
			out[k] = summarize(r, x)
		}
		return out
	case *Element:
		props := summarize(r, v.Props).(object)
		maps.DeleteFunc(props, func(_ string, v any) bool { return v == nil })
		return object{"type": v.Type, "props": props}
	case Binding:
		return object{"$binding": string(v)}
	case *Plan:
		actions := []any{}
		for _, s := range v.steps {
			var name string
			args := []any{}
			switch s.kind {
			case stepAssistant:
				name, args = "ToAssistant", []any{s.text}
				if s.context != nil {
					args = append(args, summarize(r, s.context))
				}
			case stepOpenURL:
				name, args = "OpenUrl", []any{s.text}
			case stepSet:
				name, args = "Set", []any{s.name, summarize(r, r.evaluator().eval(s.value, s.env))}
			case stepReset:
				name = "Reset"
				for _, n := range s.names {
					args = append(args, n)
				}
			case stepRun:
				name, args = "Run", []any{s.name}
			case stepCustom:
				name = s.name
				for _, p := range r.lib.Actions[name] {
					args = append(args, summarize(r, s.params[p.Name]))
				}
			}
			actions = append(actions, object{"action": name, "args": args})
		}
		return object{"actions": actions}
	}
	return v
}

func toJSON(t testing.TB, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// plainJSON is v as decoding its JSON gives it.
func plainJSON(t testing.TB, v any) any {
	t.Helper()
	var out any
	if err := json.Unmarshal([]byte(toJSON(t, v)), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

type outcome struct {
	Root       any
	Errors     []Problem
	Unresolved []string
	Orphans    []string
	Incomplete bool
	State      object
}

// outcomeOf is the program as it stands before any query answers.
func outcomeOf(t testing.TB, r *Runtime) outcome {
	t.Helper()
	out := outcome{
		Errors: r.Problems(), Unresolved: r.prog.unresolved, Orphans: r.prog.orphans,
		Incomplete: r.prog.incomplete, State: r.prog.state,
	}
	if tree := r.Tree(); tree != nil {
		out.Root = plainJSON(t, summarize(r, tree))
	}
	return out
}

func run(lib *Library, src string) *Runtime {
	r := NewRuntime(lib, nil)
	r.SetProgram(src, false)
	return r
}

func set(names []string) []string { return slices.Compact(slices.Sorted(slices.Values(names))) }

// matchAll pairs each wanted error with another one that has its fields.
func matchAll(want []object, got []any) bool {
	got = slices.Clone(got)
	slices.SortStableFunc(want, func(a, b object) int { return len(b) - len(a) })
	for _, w := range want {
		i := slices.IndexFunc(got, func(g any) bool {
			for k, v := range w {
				if g.(object)[k] != v {
					return false
				}
			}
			return true
		})
		if i < 0 {
			return false
		}
		got = slices.Delete(got, i, i+1)
	}
	return true
}

func TestPrograms(t *testing.T) {
	lib := testLibrary(t)
	cases := 0
	eachCase(t, "", func(t *testing.T, dir string) {
		cases++
		if _, err := os.Stat(dir + "/validation.json"); err == nil {
			checkValidation(t, dir)
			return
		}
		var want struct {
			Root         any
			Errors       []object
			ErrorObjects []object
			Unresolved   []string
			Orphans      []string
			Incomplete   bool
			State        object
			Statements   []string
		}
		readJSON(t, dir+"/expected.json", &want)
		compare := func(label string, r *Runtime) {
			t.Helper()
			got := outcomeOf(t, r)
			diff := func(what string, want, got any) {
				if !reflect.DeepEqual(want, got) {
					t.Errorf("%s: %s:\n got %s\nwant %s", label, what, toJSON(t, got), toJSON(t, want))
				}
			}
			diff("root", want.Root, got.Root)
			diff("unresolved", set(want.Unresolved), set(got.Unresolved))
			diff("orphans", set(want.Orphans), set(got.Orphans))
			diff("incomplete", want.Incomplete, got.Incomplete)
			if want.State != nil {
				diff("state", plainJSON(t, want.State), plainJSON(t, got.State))
			}
			errors, _ := plainJSON(t, got.Errors).([]any)
			if len(errors) != len(want.Errors) || !matchAll(want.Errors, errors) || !matchAll(want.ErrorObjects, errors) {
				t.Errorf("%s: errors:\n got %s\nwant %s %s", label, toJSON(t, errors), toJSON(t, want.Errors), toJSON(t, want.ErrorObjects))
			}
		}
		src, chunked := readProgram(t, dir)
		if patch, err := os.ReadFile(dir + "/patch.oui"); err == nil {
			src = Merge(src, string(patch))
			var names []string
			for _, m := range regexp.MustCompile(`(?m)^(\$?\w+)\s*=(?:[^=]|$)`).FindAllStringSubmatch(src, -1) {
				names = append(names, m[1])
			}
			if !slices.Equal(names, want.Statements) {
				t.Errorf("statements: got %q, want %q", names, want.Statements)
			}
		}
		r := run(lib, src)
		compare("whole", r)
		if chunked != nil {
			s := NewRuntime(lib, nil)
			for i := range chunked {
				s.SetProgram(strings.Join(chunked[:i+1], ""), true)
				s.Tree()
			}
			s.SetProgram(src, false)
			compare("streamed", s)
		}
		if strings.Contains(dir, "-roundtrip-") {
			again := run(lib, "root = "+format(lib, r.Tree()))
			if got := outcomeOf(t, again).Root; !reflect.DeepEqual(got, want.Root) {
				t.Errorf("written again:\n got %s\nwant %s", toJSON(t, got), toJSON(t, want.Root))
			}
		}
	})
	if cases < 59 {
		t.Errorf("found %d cases, want 59 or more", cases)
	}
}

// eachCase runs a subtest for each fixture that has the file named.
func eachCase(t *testing.T, file string, fn func(t *testing.T, dir string)) {
	t.Helper()
	dirs, err := filepath.Glob(fixtures + "/*/*")
	if err != nil || len(dirs) == 0 {
		t.Fatal("no fixtures", err)
	}
	for _, dir := range dirs {
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, file)); err != nil {
			continue
		}
		name, _ := filepath.Rel(fixtures, dir)
		t.Run(name, func(t *testing.T) { fn(t, dir) })
	}
}

// readProgram returns the program of a case, and its chunks if it has them.
func readProgram(t testing.TB, dir string) (string, []string) {
	t.Helper()
	if b, err := os.ReadFile(dir + "/input.oui"); err == nil {
		return string(b), nil
	}
	var chunks []string
	readJSON(t, dir+"/chunks.json", &chunks)
	return strings.Join(chunks, ""), chunks
}

func checkValidation(t *testing.T, dir string) {
	var file struct {
		Cases []struct {
			Rules map[string]any
			Value any
			Valid bool
		}
	}
	readJSON(t, dir+"/validation.json", &file)
	for _, c := range file.Cases {
		if got := Validate(c.Value, c.Rules); (got == "") != c.Valid {
			t.Errorf("Validate(%v, %v) = %q, want valid %t", c.Value, c.Rules, got, c.Valid)
		}
	}
}

// format writes a value back as an expression.
func format(lib *Library, v any) string {
	list := func(items []any) string {
		parts := make([]string, len(items))
		for i, x := range items {
			parts[i] = format(lib, x)
		}
		return strings.Join(parts, ", ")
	}
	switch v := v.(type) {
	case *Element:
		var args []any
		for _, p := range lib.Components[v.Type] {
			args = append(args, v.Props[p.Name])
		}
		for len(args) > 0 && args[len(args)-1] == nil {
			args = args[:len(args)-1]
		}
		return v.Type + "(" + list(args) + ")"
	case []any:
		return "[" + list(v) + "]"
	case map[string]any:
		var parts []string
		for _, k := range slices.Sorted(maps.Keys(v)) {
			parts = append(parts, fmt.Sprintf("%q: %s", k, format(lib, v[k])))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// testHost answers fetches at once from tools, as the fixtures ask for.
type testHost struct {
	tools  map[string]any
	calls  []any
	events []Event
}

func (h *testHost) carryOut(r *Runtime, effects []Effect) {
	for _, e := range effects {
		switch e := e.(type) {
		case Fetch:
			result, ok := h.tools[e.Tool]
			if !ok {
				h.carryOut(r, r.Deliver(e.ID, nil, fmt.Errorf("%w: %s", ErrNoTool, e.Tool)))
				continue
			}
			call := any(object{"tool": e.Tool, "args": e.Args})
			if n := len(h.calls); n == 0 || !reflect.DeepEqual(h.calls[n-1], call) {
				h.calls = append(h.calls, call)
			}
			h.carryOut(r, r.Deliver(e.ID, result, nil))
		case Event:
			h.events = append(h.events, e)
		case Wake:
		}
	}
}

// find returns the element written as the statement id, and the form around it.
func find(v any, id, form string) (*Element, string) {
	switch v := v.(type) {
	case *Element:
		if v.Statement == id {
			return v, form
		}
		if v.Type == "Form" {
			form = v.Props["name"].(string)
		}
		for _, p := range v.Props {
			if el, form := find(p, id, form); el != nil {
				return el, form
			}
		}
	case []any:
		for _, x := range v {
			if el, form := find(x, id, form); el != nil {
				return el, form
			}
		}
	}
	return nil, ""
}

func TestInteractions(t *testing.T) {
	lib := testLibrary(t)
	cases := 0
	eachCase(t, "interactions.json", func(t *testing.T, dir string) {
		cases++
		var file struct {
			Interactions []struct {
				Click  string
				Type   []string
				Tool   string
				Result any
			}
			Expected struct {
				Events    []object
				State     object
				ToolCalls []any
			}
		}
		readJSON(t, dir+"/interactions.json", &file)
		src, _ := readProgram(t, dir)
		host := &testHost{tools: map[string]any{}, calls: []any{}}
		r := NewRuntime(lib, nil)
		mounted := false
		for _, in := range file.Interactions {
			if in.Tool != "" {
				host.tools[in.Tool] = in.Result
				continue
			}
			if !mounted {
				mounted = true
				host.carryOut(r, r.SetProgram(src, false))
			}
			id := in.Click
			if in.Type != nil {
				id = in.Type[0]
			}
			el, form := find(r.Tree(), id, "")
			if el == nil {
				t.Fatalf("nothing drawn for %s", id)
			}
			switch value, bound := el.Props["value"].(Binding); {
			case in.Type == nil:
				action, _ := el.Props["action"].(*Plan)
				host.carryOut(r, r.Act(action, form, text(el.Props["label"])))
			case bound:
				host.carryOut(r, r.Write(string(value), in.Type[1]))
			default:
				host.carryOut(r, r.WriteField(form, text(el.Props["name"]), "input", in.Type[1]))
			}
		}
		if len(host.events) != len(file.Expected.Events) {
			t.Errorf("events: got %s, want %s", toJSON(t, host.events), toJSON(t, file.Expected.Events))
		}
		for i, want := range file.Expected.Events[:min(len(host.events), len(file.Expected.Events))] {
			e := host.events[i]
			got := object{"type": e.Type, "params": e.Params, "humanFriendlyMessage": e.Message, "formState": e.Fields}
			if e.Form != "" {
				got["formName"] = e.Form
			}
			got = plainJSON(t, got).(object)
			for k, v := range want {
				if !reflect.DeepEqual(got[k], v) {
					t.Errorf("event %d: %s: got %s, want %s", i, k, toJSON(t, got[k]), toJSON(t, v))
				}
			}
		}
		for name, want := range file.Expected.State {
			if got := r.State(name); !reflect.DeepEqual(got, want) {
				t.Errorf("state %s: got %s, want %s", name, toJSON(t, got), toJSON(t, want))
			}
		}
		if file.Expected.ToolCalls != nil && !reflect.DeepEqual(host.calls, file.Expected.ToolCalls) {
			t.Errorf("tool calls: got %s, want %s", toJSON(t, host.calls), toJSON(t, file.Expected.ToolCalls))
		}
	})
	if cases < 12 {
		t.Errorf("found %d cases, want 12 or more", cases)
	}
}
