package openui

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

// report collects the problems found while statement is worked on.
type report struct {
	source    string
	problems  []Problem // the first maxProblems
	count     int       // of all
	statement string
	// partial is set while the program ends in the middle of a value, which
	// may still grow into a valid one.
	partial bool
}

func (r *report) add(code, component, path, message, hint string) {
	if r.count++; r.count > maxProblems {
		return
	}
	r.problems = append(r.problems, Problem{
		Source: r.source, Code: code, Statement: r.statement,
		Component: component, Path: path, Message: message, Hint: hint,
	})
}

func (r *report) mismatch(component, path, want, got string) {
	r.add("type-mismatch", component, path, fmt.Sprintf("field %q expects %s but got %s", path, want, got), "")
}

// absent reports that a required argument is missing, or null when given.
func (r *report) absent(component, path string, given bool, hint string) {
	if given {
		r.add("null-required", component, path, fmt.Sprintf("required field %q cannot be null", path), hint)
	} else {
		r.add("missing-required", component, path, fmt.Sprintf("missing required field %q", path), hint)
	}
}

func (r *report) excess(component string, takes, got int) {
	if got > takes {
		r.add("excess-args", component, "", fmt.Sprintf("%s takes %d arg(s), got %d (%d excess dropped)", component, takes, got, got-takes), "")
	}
}

func typeName(v any) string {
	switch v := v.(type) {
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "boolean"
	case []any:
		return "array"
	case *Element:
		return "component " + v.Type
	}
	return "object"
}

// check fits v to t, the type of component's field at path (§8.2). It leaves
// out the list items and optional fields that are not valid, reporting each,
// and returns false when v itself is not.
func (r *report) check(v any, t *Type, component, path string) (any, bool) {
	if v == nil || t.Kind == Any && t.Enum == nil || t.Kind == Action {
		return v, true
	}
	if _, ok := v.(expr); ok {
		return v, true // known only as the program runs
	}
	if _, ok := v.(*Element); ok != (t.Kind == Component) {
		r.mismatch(component, path, t.String(), typeName(v))
		return nil, false
	}
	switch t.Kind {
	case List:
		list, ok := v.([]any)
		if !ok {
			r.mismatch(component, path, "array", typeName(v))
			return nil, false
		}
		if t.Elem == nil {
			return v, true
		}
		out := make([]any, 0, len(list))
		for i, item := range list {
			if item, ok := r.check(item, t.Elem, component, fmt.Sprintf("%s/%d", path, i)); ok {
				out = append(out, item)
			}
		}
		return out, true
	case Object:
		m, ok := v.(map[string]any)
		if !ok {
			r.mismatch(component, path, "object", typeName(v))
			return nil, false
		}
		return r.checkFields(m, t.Fields, component, path)
	case String, Number, Bool:
		if want := (Type{Kind: t.Kind}).String(); typeName(v) != want {
			r.mismatch(component, path, want, typeName(v))
			return nil, false
		}
	case Any, Component, Action:
	}
	if t.Enum != nil && !r.partial && isScalar(v) && !slices.Contains(t.Enum, v) {
		want, _ := json.Marshal(t.Enum)
		got, _ := json.Marshal(v)
		r.mismatch(component, path, "one of "+string(want), string(got))
		return nil, false
	}
	return v, true
}

func (r *report) checkFields(m map[string]any, fields []Param, component, path string) (any, bool) {
	out, valid := maps.Clone(m), true
	for i := range fields {
		f := &fields[i]
		at := path + "/" + f.Name
		v, given := m[f.Name]
		if v == nil {
			switch {
			case f.Default != nil:
				out[f.Name] = f.Default
			case f.Required && !r.partial:
				r.absent(component, at, given, "")
				valid = false
			}
			continue
		}
		v, ok := r.check(v, &f.Type, component, at)
		switch {
		case ok:
			out[f.Name] = v
		case f.Default != nil:
			out[f.Name] = f.Default
		case f.Required:
			valid = false
		default:
			delete(out, f.Name)
		}
	}
	return out, valid
}
