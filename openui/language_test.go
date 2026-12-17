package openui

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func codes(problems []Problem) []string {
	out := []string{}
	for _, p := range problems {
		out = append(out, p.Code)
	}
	return out
}

// valueOf works out an expression, as the default of a state.
func valueOf(t *testing.T, declared, expr string) any {
	t.Helper()
	r := run(testLibrary(t), declared+"\n$v = "+expr+"\nroot = Stack([])")
	if p := r.Problems(); len(p) > 0 {
		t.Errorf("%s: %v", expr, p)
	}
	return r.State("$v")
}

func TestFences(t *testing.T) {
	for name, src := range map[string]string{
		"a script is not the program":  "Here:\n```openui-js\nlet x = 1\n```\n```openui\nroot = Stack([])\n```",
		"code after the tag":           "Use ```x``` inline\n```openui root = Stack([])\n```",
		"a stray fence after it":       "root = Stack([])\n```\n```js\nfoo()\n```",
		"not closed yet":               "Sure!\n```openui\nroot = Stack([])",
		"a fence inside a string":      "root = Stack([t])\nt = Text(\"```\nx = 1\n```\")",
		"Windows line ends":            "```openui\r\nroot = Stack([])\r\n```\r\n",
		"a byte order mark in front":   "\ufeffroot = Stack([])",
		"a comment before the program": "```openui\n// a page\n# of mine\nroot = Stack([])\n```",
	} {
		r := run(testLibrary(t), src)
		if r.Tree() == nil || len(r.Problems()) > 0 {
			t.Errorf("%s: tree %v, problems %v", name, r.Tree(), r.Problems())
		}
	}
}

func TestExpressions(t *testing.T) {
	const declared = "$a = 2\n$s = \"héllo\"\n$rows = [{n: 3, t: \"b\"}, {n: \"10\", t: \"A\"}, {n: 1.5, t: \"é\"}, {n: null, t: \"f\"}]"
	for expr, want := range map[string]any{
		"1 + 2 * 3 - 4 / 2":                 5.0,
		"-$a - -1":                          -1.0,
		"7 % 0 + 1 / 0":                     0.0,
		"\"n: \" + null + 1":                "n: 1",
		"1 == \"1\"":                        true,
		"null == false":                     false,
		"[1] == \"1\"":                      true,
		"!\"\" && $a":                       2.0,
		"0 || \"none\"":                     "none",
		"$a > 1 ? \"x\" : 0":                "x",
		"$s.length":                         5.0,
		"$s[1]":                             "é",
		"$rows.length":                      4.0,
		"$rows.t":                           []any{"b", "A", "é", "f"},
		"$rows[1].t":                        "A",
		"$rows[9].t":                        nil,
		"$rows[0.5]":                        nil,
		"0.1 + 0.2 + \"\"":                  "0.30000000000000004",
		"1e21 + \"\"":                       "1e+21",
		"0.0000001 + \"\"":                  "1e-7",
		"@Count($rows)":                     4.0,
		"@Sum($rows.n)":                     14.5,
		"@Avg([])":                          0.0,
		"@Min([3, \"2\", 5])":               2.0,
		"@Max($rows.n)":                     10.0,
		"@First([])":                        nil,
		"@Last([1, 2])":                     2.0,
		"@Sort($rows, \"t\").t":             []any{"A", "b", "é", "f"},
		"@Sort([10, 9, 1], \"\", \"desc\")": []any{10.0, 9.0, 1.0},
		"@Filter($rows, \"n\", \">\", 2).t": []any{"b", "A"},
		"@Filter($rows, \"t\", \"contains\", \"A\").n": []any{"10"},
		"@Round(2.5)":                     3.0,
		"@Round(-2.5)":                    -2.0,
		"@Round(0.49999999999999994)":     0.0,
		"@Round([1.26, [2.55, null]], 1)": []any{1.3, []any{2.6, 0.0}},
		"@Floor([1.9, -1.1])":             []any{1.0, -2.0},
		"@Ceil(1.1)":                      2.0,
		"@Abs([-2, [-3]])":                []any{2.0, []any{3.0}},
		"@Each([1, 2], \"x\", @Each([10], \"y\", x * y))": []any{[]any{10.0}, []any{20.0}},
		"@Each([1, 2], x, {v: x, two: $a})":               []any{object{"v": 1.0, "two": 2.0}, object{"v": 2.0, "two": 2.0}},
		"[missing, null, @Each([1], \"x\", x)]":           []any{nil, []any{1.0}},
		"@Count([missing, null, 1, 2])":                   3.0,
		"{\"a b\": 1, c: {d: [true]}}":                    object{"a b": 1.0, "c": object{"d": []any{true}}},
	} {
		if got := valueOf(t, declared, expr); !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %#v, want %#v", expr, got, want)
		}
	}
}

func TestStateDefaultsReadEarlierState(t *testing.T) {
	r := run(testLibrary(t), "$a = 2\n$tax = $a * 0.5\n$late = $b\n$b = 5\n$list = [$a, {x: $a + 1}]\nroot = Stack([])")
	want := object{"$a": 2.0, "$tax": 1.0, "$late": nil, "$b": 5.0, "$list": []any{2.0, object{"x": 3.0}}}
	if !reflect.DeepEqual(r.state, want) {
		t.Errorf("state = %v, want %v", r.state, want)
	}
}

func TestQueryCycles(t *testing.T) {
	for queries, want := range map[string]bool{
		"q1 = Query(\"t\", {x: q2.rows})\nq2 = Query(\"t\", {x: q1.rows})": true,
		"q1 = Query(\"t\", {x: q1.rows})":                                  true,
		"q1 = Query(\"t\", {})\nq2 = Query(\"t\", {x: q1.rows})":           false,
	} {
		r := NewRuntime(testLibrary(t), nil)
		effects := r.SetProgram(queries+"\nroot = Stack([])", false)
		if got := slices.Contains(codes(r.Problems()), "query-cycle"); got != want || want && len(effects) > 0 {
			t.Errorf("%s: cycle %t, want %t; effects %v", queries, got, want, effects)
		}
	}
}

func TestComponentsInExpressions(t *testing.T) {
	// A page that a condition chooses, rows from @Each, and a bad literal in one.
	r := run(testLibrary(t), `root = $tab == "a" ? first : second
$tab = "a"
first = Stack(@Each([1, 2], "n", Metric("m" + n, n)))
second = Stack([Input("q", "Search", $tab), Text(5)])`)
	tree := r.Tree()
	if tree == nil || tree.Statement != "first" || len(tree.Props["children"].([]any)) != 2 {
		t.Fatalf("tree = %+v", tree)
	}
	r.Write("$tab", "b")
	tree = r.Tree()
	if tree.Statement != "second" {
		t.Fatalf("tree = %+v", tree)
	}
	children := tree.Props["children"].([]any)
	if len(children) != 1 || children[0].(*Element).Props["value"] != Binding("$tab") {
		t.Errorf("children = %+v", children)
	}
	if got := codes(r.Problems()); !slices.Equal(got, []string{"type-mismatch"}) {
		t.Errorf("problems = %v", r.Problems())
	}
}

func TestSignature(t *testing.T) {
	enum := Type{Kind: String, Enum: []any{"a", "b"}}
	got := Signature("Table", []Param{
		{Name: "columns", Type: Type{Kind: List, Elem: &Type{Kind: Component, Of: []string{"Col"}}}, Required: true},
		{Name: "sort", Type: enum, Bindable: true},
		{Name: "marks", Type: Type{Kind: List, Elem: &enum}},
		{Name: "page", Type: Type{Kind: Object, Fields: []Param{{Name: "size", Type: Type{Kind: Number}, Required: true}}}},
	})
	want := `Table(columns: Col[], sort?: $binding<"a" | "b">, marks?: ("a" | "b")[], page?: {size: number})`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestLibraryCheck(t *testing.T) {
	for want, lib := range map[string]*Library{
		"reserved name": {Functions: map[string]Func{"Count": {}}},
		"uppercase":     {Components: map[string][]Param{"text": nil}},
		"is both":       {Components: map[string][]Param{"Copy": nil}, Actions: map[string][]Param{"Copy": nil}},
		"root":          {Root: "Page"},
	} {
		if err := lib.Check(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Check() = %v, want %q", err, want)
		}
	}
}

func TestMerge(t *testing.T) {
	const program = "root = Stack([a, b])\na = Text(\"a\")\nb = Text(\"b\")\n$s = 1"
	for patch, want := range map[string]string{
		"":                             program,
		"Sorry, I can't.":              program,
		"a = Text(\"new\")":            "root = Stack([a, b])\na = Text(\"new\")\nb = Text(\"b\")\n$s = 1",
		"root = Stack([b])":            "root = Stack([b])\nb = Text(\"b\")\n$s = 1",
		"b = null\n$s = null":          "root = Stack([a, b])\na = Text(\"a\")",
		"a = null\na = Text(\"back\")": "root = Stack([a, b])\nb = Text(\"b\")\n$s = 1\na = Text(\"back\")",
		"root = null":                  "a = Text(\"a\")\nb = Text(\"b\")\n$s = 1",
	} {
		if got := Merge(program, patch); got != want {
			t.Errorf("Merge(%q):\n got %q\nwant %q", patch, got, want)
		}
	}
}

func TestObjectProps(t *testing.T) {
	lib := testLibrary(t)
	lib.Components["Axis"] = []Param{{Name: "options", Required: true, Type: Type{Kind: Object, Fields: []Param{
		{Name: "title", Type: Type{Kind: String}, Required: true},
		{Name: "side", Type: Type{Kind: String, Enum: []any{"left", "right"}}, Default: "left"},
		{Name: "max", Type: Type{Kind: Number}},
	}}}}
	for src, want := range map[string]struct {
		options any
		codes   []string
	}{
		`{title: "a", max: 2, more: true}`:      {object{"title": "a", "side": "left", "max": 2.0, "more": true}, []string{}},
		`{title: "a" + $n, max: $n}`:            {object{"title": "a1", "side": "left", "max": 1.0}, []string{}},
		`{title: "a", side: "top", max: "big"}`: {object{"title": "a", "side": "left"}, []string{"type-mismatch", "type-mismatch"}},
		`{max: 2}`:                              {nil, []string{"missing-required"}},
		`{title: null}`:                         {nil, []string{"null-required"}},
		`{title: [1]}`:                          {nil, []string{"type-mismatch"}},
		`"a"`:                                   {nil, []string{"type-mismatch"}},
		`Text("a")`:                             {nil, []string{"type-mismatch"}},
	} {
		r := run(lib, "root = Stack([Axis("+src+")])\n$n = 1")
		var got any
		if c := r.Tree().Props["children"].([]any); len(c) > 0 {
			got = c[0].(*Element).Props["options"]
		}
		if !reflect.DeepEqual(got, want.options) || !slices.Equal(codes(r.Problems()), want.codes) {
			t.Errorf("%s: got %v and %v, want %v and %v", src, got, r.Problems(), want.options, want.codes)
		}
	}
}

func TestNumbers(t *testing.T) {
	for s, want := range map[string]string{
		"": "0", " 12 ": "12", "0x1F": "31", "0b101": "5", "0o17": "15", "0x": "NaN", "0xg": "NaN", "1e3": "1000", ".5": "0.5", "5.": "5",
		"-1.50": "-1.5", "1_000": "NaN", "nan": "NaN", "inf": "NaN", "-Infinity": "-Infinity", "1e400": "Infinity", "12px": "NaN",
		"123456789012345680000": "123456789012345680000", "1.5e-9": "1.5e-9", "-0": "0",
	} {
		if got := numberToString(stringToNumber(s)); got != want {
			t.Errorf("Number(%q) = %s, want %s", s, got, want)
		}
	}
	for s, want := range map[string]string{"12px": "12", " -1.5e2x": "-150", "Infinityx": "Infinity", "px": "NaN", "1e": "1"} {
		if got := numberToString(parseFloat(s)); got != want {
			t.Errorf("parseFloat(%q) = %s, want %s", s, got, want)
		}
	}
}

func TestFilterAndText(t *testing.T) {
	const declared = "$l = [{a: {b: 1}, c: [5]}, {a: {b: 2}, c: [6]}]"
	for expr, want := range map[string]any{
		"@Count(@Filter($l, \"a.b\", \"==\", 2))":    1.0,
		"@Count(@Filter($l, \"a.b\", \"!=\", 2))":    1.0,
		"@Count(@Filter($l, \"c.0\", \">=\", 5))":    2.0,
		"@Count(@Filter($l, \"c.0\", \"<=\", 5))":    1.0,
		"@Count(@Filter($l, \"c.0\", \"<\", 6))":     1.0,
		"@Count(@Filter($l, \"c.9\", \"==\", null))": 2.0,
		"@Count(@Filter($l, \"c\", \"like\", 1))":    0.0,
		"[1, null, [true, \"x\"], {}] + \"\"":        "1,,true,x,[object Object]",
		"$l == $l":                                   false,
		"\"abc\"[9]":                                 nil,
		"@Sort(5, \"a\")":                            5.0,
	} {
		if got := valueOf(t, declared, expr); !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %#v, want %#v", expr, got, want)
		}
	}
}

func TestProblemString(t *testing.T) {
	p := Problem{Code: "no-root", Statement: "root", Message: "No root", Hint: "Add one"}
	if got := p.String(); got != "root: [no-root] No root (Add one)" {
		t.Error(got)
	}
}
