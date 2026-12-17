package openui

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

// collators compare text as a person sorts it: "a" before "B", "é" by "e".
// A Collator is not safe for concurrent use.
var collators = sync.Pool{New: func() any { return collate.New(language.Und) }}

// builtin calls a built-in function other than @Each (§3.4).
func (e *evaluator) builtin(name string, args []any) any {
	list, isList := args[0].([]any)
	if !e.spend(len(list) / 8) {
		return nil
	}
	switch name {
	case "Count":
		return float64(len(list))
	case "First", "Last":
		if len(list) == 0 {
			return nil
		}
		if name == "First" {
			return list[0]
		}
		return list[len(list)-1]
	case "Sum", "Avg":
		sum := 0.0
		for _, v := range list {
			sum += toNumber(v)
		}
		if name == "Avg" && len(list) > 0 {
			sum /= float64(len(list))
		}
		return sum
	case "Min", "Max":
		if len(list) == 0 {
			return 0.0
		}
		best := toNumber(list[0])
		for _, v := range list[1:] {
			if name == "Min" {
				best = min(best, toNumber(v))
			} else {
				best = max(best, toNumber(v))
			}
		}
		return best
	case "Filter":
		out, path := []any{}, text(args[1])
		for _, item := range list {
			if e.matches(field(item, path), args[2], args[3]) {
				out = append(out, item)
			}
		}
		return out
	case "Sort":
		if !isList {
			return args[0]
		}
		return e.sorted(list, text(args[1]), text(args[2]) == "desc")
	case "Round":
		factor := math.Pow(10, toNumber(args[1]))
		return e.elementwise(args[0], func(n float64) float64 {
			// The conversion keeps the compiler from fusing the product with
			// round's subtraction, which loses halves such as 2.55*10.
			if r := round(float64(n*factor)) / factor; !math.IsNaN(r) && !math.IsInf(r, 0) {
				return r
			}
			return n
		})
	case "Abs":
		return e.elementwise(args[0], math.Abs)
	case "Floor":
		return e.elementwise(args[0], math.Floor)
	case "Ceil":
		return e.elementwise(args[0], math.Ceil)
	}
	return nil
}

// elementwise applies fn to a number, or to each in a list.
func (e *evaluator) elementwise(v any, fn func(float64) float64) any {
	list, ok := v.([]any)
	if !ok || !e.spend(1) {
		return fn(toNumber(v))
	}
	out := make([]any, len(list))
	for i, x := range list {
		out[i] = e.elementwise(x, fn)
	}
	return out
}

// field reads a dot path in v. The empty path is v itself.
func field(v any, path string) any {
	if path == "" {
		return v
	}
	for part := range strings.SplitSeq(path, ".") {
		switch x := v.(type) {
		case map[string]any:
			v = x[part]
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(x) {
				return nil
			}
			v = x[i]
		default:
			return nil
		}
	}
	return v
}

func (e *evaluator) matches(v, op, want any) bool {
	switch text(op) {
	case "", "==":
		return e.equal(v, want)
	case "!=":
		return !e.equal(v, want)
	case ">":
		return toNumber(v) > toNumber(want)
	case "<":
		return toNumber(v) < toNumber(want)
	case ">=":
		return toNumber(v) >= toNumber(want)
	case "<=":
		return toNumber(v) <= toNumber(want)
	case "contains":
		return strings.Contains(e.text(v), e.text(want))
	}
	return false
}

func (e *evaluator) sorted(list []any, path string, desc bool) []any {
	type row struct {
		item    any
		text    string
		num     float64
		numeric bool
	}
	rows := make([]row, len(list))
	for i, item := range list {
		v := field(item, path)
		r := row{item: item, text: e.text(v)}
		switch v := v.(type) {
		case float64:
			r.num, r.numeric = v, true
		case string:
			r.num = stringToNumber(v)
			r.numeric = v != "" && !math.IsNaN(r.num)
		}
		rows[i] = r
	}
	e.spend(len(list))
	c := collators.Get().(*collate.Collator)
	defer collators.Put(c)
	slices.SortStableFunc(rows, func(a, b row) int {
		var order int
		if a.numeric && b.numeric {
			switch {
			case a.num < b.num:
				order = -1
			case a.num > b.num:
				order = 1
			}
		} else {
			order = c.CompareString(a.text, b.text)
		}
		if desc {
			return -order
		}
		return order
	})
	out := make([]any, len(rows))
	for i, r := range rows {
		out[i] = r.item
	}
	return out
}
