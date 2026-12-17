package openui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// A program from a model can be anything. Each here must finish soon, without
// a panic, and tell what was left out.

// budget is far above what a case takes, also under the race detector.
const budget = 10 * time.Second

func drawn(t *testing.T, src string) *Runtime {
	t.Helper()
	if len(src) > maxSource {
		t.Fatalf("the program has %d bytes", len(src))
	}
	start := time.Now()
	r := run(testLibrary(t), src)
	r.Tree()
	if took := time.Since(start); took > budget {
		t.Errorf("took %v", took)
	}
	return r
}

func fill(unit string) string { return strings.Repeat(unit, (maxSource-200)/len(unit)) }

func numbers(n int) string {
	return strings.TrimSuffix(strings.Repeat("7,", n), ",")
}

func TestHostilePrograms(t *testing.T) {
	var chain, heights strings.Builder
	chain.WriteString("root = Stack([s0])\n")
	for i := range 8000 {
		fmt.Fprintf(&chain, "s%d = Stack([s%d])\n", i, i+1)
	}
	// Each adds its own nesting to that of the one before, which is worked out already.
	heights.WriteString("root = Stack([])\nh0 = []\n")
	for i := range 600 {
		fmt.Fprintf(&heights, "h%d = %sh%d%s\nq%d = Mutation(\"t\", h%d)\n", i+1, strings.Repeat("[", 180), i, strings.Repeat("]", 180), i, i+1)
	}
	doubling := "root = Stack([s0])\n"
	for i := range 60 {
		doubling += fmt.Sprintf("s%d = Stack([s%d, s%d])\n", i, i+1, i+1)
	}
	var states strings.Builder
	states.WriteString("root = Stack([])\n$l = [" + numbers(1000) + "]\n")
	for i := range 2000 {
		fmt.Fprintf(&states, "$s%d = @Each($l, \"a\", @Each($l, \"b\", a * b))\n", i)
	}

	for name, c := range map[string]struct{ src, code string }{
		"brackets":            {"root = Stack(" + fill("["), "too-deep"},
		"objects":             {"root = Stack(" + fill("{a:"), "too-deep"},
		"calls":               {"root = " + fill("Stack("), "too-deep"},
		"sums":                {"root = Stack([Text(\"\"" + fill("+1") + ")])", "too-deep"},
		"nots":                {"root = Stack([Text(" + fill("!") + "x)])", "too-deep"},
		"members":             {"root = Stack([Text(x" + fill(".b") + ")])\nx = {}", "too-deep"},
		"conditions":          {"root = Stack([Text(" + fill("1?") + ")])", "too-deep"},
		"references":          {chain.String(), "too-deep"},
		"heights":             {heights.String(), "too-deep"},
		"doubling references": {doubling + "s60 = Text(\"leaf\")", "too-large"},
		"nested loops": {"root = Stack(@Each(xs, \"a\", Stack(@Each(xs, \"b\", Stack(@Each(xs, \"c\", Text(\"x\")))))))\nxs = [" +
			numbers(1000) + "]", "too-large"},
		"state defaults": {states.String(), "too-large"},
		"list to text": {"root = Stack(@Each(xs, \"a\", Text(\"\" + @Each(xs, \"b\", \"" + strings.Repeat("y", 10_000) + "\"))))\nxs = [" +
			numbers(1000) + "]", "too-large"},
		"unknown components": {"root = Stack([" + fill("Nope(),") + "])", "unknown-component"},
		"too many queries": {"root = Stack([])\n" + strings.Repeat("q = 1\n", 10) + func() (s string) {
			for i := range 500 {
				s += fmt.Sprintf("q%d = Query(\"t\", {i: %d})\n", i, i)
			}
			return s
		}(), "too-large"},
	} {
		t.Run(name, func(t *testing.T) {
			r := drawn(t, c.src)
			if got := codes(r.Problems()); !slices.Contains(got, c.code) {
				t.Errorf("problems = %v, want %s", got, c.code)
			}
			if n := len(r.Problems()); n > 2*maxProblems {
				t.Errorf("%d problems", n)
			}
		})
	}
	if r := run(testLibrary(t), fill("x")+strings.Repeat(" ", 300)); !slices.Equal(codes(r.Problems()), []string{"too-large"}) {
		t.Errorf("too long: %v", r.Problems())
	}
}

// An action that doubles a state each time it runs stops growing.
func TestGrowingState(t *testing.T) {
	r := run(testLibrary(t), `root = Stack([text, list, deep])
$s = "x"
$l = [1]
$d = 1
text = Button("t", @Set($s, $s + $s))
list = Button("l", @Set($l, [$l, $l]))
deep = Button("d", @Set($d, {d: $d}))`)
	start := time.Now()
	for range 300 {
		act(t, r, "text")
		act(t, r, "list")
		act(t, r, "deep")
		r.Tree()
	}
	if n := len(r.State("$s").(string)); n > maxString {
		t.Errorf("a text of %d bytes", n)
	}
	if len(r.Changed()) != 3 {
		t.Errorf("state that can't be saved: %d of 3 saved", len(r.Changed()))
	}
	if took := time.Since(start); took > budget {
		t.Errorf("took %v", took)
	}
}

// Every prefix of every fixture can be drawn, as a stream comes, and a stream
// ends as the whole program does.
func TestEveryPrefix(t *testing.T) {
	lib := testLibrary(t)
	eachCase(t, "expected.json", func(t *testing.T, dir string) {
		src, _ := readProgram(t, dir)
		r := NewRuntime(lib, nil)
		for i := range src {
			if effects := r.SetProgram(src[:i], true); len(effects) > 0 || len(r.Problems()) > 0 {
				t.Fatalf("%q: effects %v, problems %v while streaming", src[:i], effects, r.Problems())
			}
			r.Tree()
		}
		r.SetProgram(src, false)
		got, want := toJSON(t, outcomeOf(t, r)), toJSON(t, outcomeOf(t, run(lib, src)))
		if got != want {
			t.Errorf("streamed:\n got %s\nwant %s", got, want)
		}
	})
}

func FuzzProgram(f *testing.F) {
	lib := testLibrary(f)
	for _, src := range []string{listProgram, saveProgram, "```openui\n$a = 'it\\'s'\nroot = $a ? Stack([Text(\"\\u00e9\")]) : b\n```"} {
		f.Add(src, 20)
	}
	f.Fuzz(func(t *testing.T, src string, cut int) {
		r := NewRuntime(lib, nil)
		if cut >= 0 && cut < len(src) {
			r.SetProgram(src[:cut], true)
			r.Tree()
		}
		effects := r.SetProgram(src, false)
		for _, e := range fetches(effects) {
			r.Deliver(e.ID, map[string]any{"rows": []any{1, "x", nil}}, nil)
		}
		var press func(v any)
		press = func(v any) {
			switch v := v.(type) {
			case *Element:
				for _, p := range v.Props {
					press(p)
				}
			case []any:
				for _, x := range v {
					press(x)
				}
			case *Plan:
				r.Act(v, "", "")
			case Binding:
				r.Write(string(v), "typed")
			}
		}
		if tree := r.Tree(); tree != nil {
			press(tree)
		}
		r.Tree()
		r.Problems()
		// An empty edit keeps the program as it is.
		if got := Merge(src, ""); got != stripFences(src) {
			t.Errorf("Merge with nothing = %q", got)
		}
	})
}

const benchProgram = `root = Stack([card, table, list])
$q = ""
card = Card("Spending", [Metric("Total", @Sum(items.rows.amount)), Input("q", "Search", $q)])
shown = @Filter(items.rows, "name", "contains", $q)
table = Table([Col("Name", shown.name), Col("Amount", shown.amount)])
list = Stack(@Each(shown, "r", Button(r.name, @Action([@Run(drop), @Set($q, r.name)]))))
drop = Mutation("drop", {q: $q})
items = Query("items", {}, {rows: []})`

func BenchmarkParse(b *testing.B) {
	lib := testLibrary(b)
	b.SetBytes(int64(len(benchProgram)))
	for b.Loop() {
		parse(benchProgram, lib, true)
	}
}

func BenchmarkTree(b *testing.B) {
	r := NewRuntime(testLibrary(b), nil)
	f := fetches(r.SetProgram(benchProgram, false))[0]
	rows := []any{}
	for i := range 100 {
		rows = append(rows, map[string]any{"name": fmt.Sprint("item ", i), "amount": i})
	}
	r.Deliver(f.ID, map[string]any{"rows": rows}, nil)
	for b.Loop() {
		r.drawn = false
		r.Tree()
	}
}
