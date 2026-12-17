package openui

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func fetches(effects []Effect) []Fetch {
	var out []Fetch
	for _, e := range effects {
		if f, ok := e.(Fetch); ok {
			out = append(out, f)
		}
	}
	return out
}

// only returns the one fetch among effects.
func only(t *testing.T, effects []Effect) Fetch {
	t.Helper()
	f := fetches(effects)
	if len(f) != 1 {
		t.Fatalf("effects = %+v, want one fetch", effects)
	}
	return f[0]
}

func act(t *testing.T, r *Runtime, button string) []Effect {
	t.Helper()
	el, form := find(r.Tree(), button, "")
	if el == nil {
		t.Fatalf("no button %s", button)
	}
	action, _ := el.Props["action"].(*Plan)
	return r.Act(action, form, text(el.Props["label"]))
}

const listProgram = `root = Stack([Metric("Failed", @Count(@Filter(runs.rows, "state", "==", "failed")))])
$q = "all"
filter = $q
runs = Query("runs", {filter: filter}, {rows: []}, 0.1)`

func failed(t *testing.T, r *Runtime) float64 {
	t.Helper()
	return r.Tree().Props["children"].([]any)[0].(*Element).Props["value"].(float64)
}

func rows(states ...string) map[string]any {
	out := []map[string]any{}
	for _, s := range states {
		out = append(out, map[string]any{"state": s})
	}
	return map[string]any{"rows": out}
}

func TestQueryAnswers(t *testing.T) {
	now := time.Unix(1000, 0)
	r := NewRuntime(testLibrary(t), nil)
	r.now = func() time.Time { return now }
	first := only(t, r.SetProgram(listProgram, false))
	if !reflect.DeepEqual(first.Args, map[string]any{"filter": "all"}) {
		t.Errorf("args = %v", first.Args)
	}
	second := only(t, r.Write("$q", "mine")) // through the statement filter
	if len(r.Deliver(first.ID, rows("failed"), nil)) > 0 || failed(t, r) != 0 {
		t.Error("an answer to old arguments was used")
	}
	if !r.Loading() {
		t.Error("not loading")
	}
	effects := r.Deliver(second.ID, rows("failed", "done", "failed"), nil)
	if failed(t, r) != 2 || r.Loading() {
		t.Errorf("failed = %v", failed(t, r))
	}
	due := now.Add(minRefresh)
	if !reflect.DeepEqual(effects, []Effect{Wake{due}}) {
		t.Errorf("effects = %v, want a wake at %v", effects, due)
	}
	if f := fetches(r.Tick()); len(f) > 0 {
		t.Errorf("fetched early: %v", f)
	}
	now = due
	third := only(t, r.Tick())
	r.Deliver(third.ID, nil, errors.New("offline"))
	if failed(t, r) != 2 {
		t.Error("the last answer went with a failed refresh")
	}
	if p := r.Problems(); len(p) != 1 || p[0].Code != "tool-error" || p[0].Tool != "runs" {
		t.Errorf("problems = %v", p)
	}
	fourth := only(t, r.Refresh())
	r.Deliver(fourth.ID, rows(), nil)
	if len(r.Problems()) > 0 || failed(t, r) != 0 {
		t.Errorf("problems = %v", r.Problems())
	}
	// Nothing is due while an edit streams, and the page asks again after it.
	now = now.Add(time.Hour)
	r.SetProgram(listProgram, true)
	if got := r.Tick(); len(got) > 0 {
		t.Errorf("tick while streaming: %v", got)
	}
	if got := r.SetProgram(listProgram, false); len(got) != 1 {
		t.Errorf("after an edit: %v, want the wake that is due", got)
	}
}

func TestQueryWaitsForTheOneItReads(t *testing.T) {
	r := NewRuntime(testLibrary(t), nil)
	a := only(t, r.SetProgram(`root = Stack([Metric("n", @Count(details.rows))])
first = Query("a", {}, {id: null})
details = Query("b", {id: first.id}, {rows: []})`, false))
	b := only(t, r.Deliver(a.ID, map[string]any{"id": 7}, nil))
	if b.Tool != "b" || b.Args["id"] != 7.0 {
		t.Errorf("fetch = %+v", b)
	}
	r.Deliver(b.ID, map[string]any{"rows": []int{1, 2}}, nil)
	if failed(t, r) != 2 {
		t.Errorf("count = %v", failed(t, r))
	}
}

func TestEditKeepsData(t *testing.T) {
	r := NewRuntime(testLibrary(t), nil)
	f := only(t, r.SetProgram(listProgram, false))
	r.Deliver(f.ID, rows("failed"), nil)
	r.SetProgram("root = Stack([Metric(\"Failed\", 1)])", true) // the query has not come yet
	if f := fetches(r.SetProgram(listProgram, false)); len(f) > 0 || failed(t, r) != 1 {
		t.Errorf("after an edit: fetches %v, failed %v", f, failed(t, r))
	}
}

func TestStateAcrossPrograms(t *testing.T) {
	r := NewRuntime(testLibrary(t), map[string]any{"$kept": "saved"})
	r.SetProgram("root = Stack([])\n$kept = \"a\"\n$own = \"b\"\n$new = \"c", true)
	r.SetProgram("root = Stack([])\n$kept = \"a\"\n$own = \"b\"\n$new = \"cd\"", false)
	if r.State("$kept") != "saved" || r.State("$new") != "cd" {
		t.Errorf("state = %v", r.state)
	}
	r.Write("$own", "typed")
	r.WriteField("login", "name", "input", "Ann")
	r.SetProgram("root = Stack([])\n$kept = 1\n$own = 2\n$new = 3", false)
	want := map[string]any{"$kept": "saved", "$own": "typed", "login": map[string]any{
		"name": map[string]any{"value": "Ann", "componentType": "input"},
	}}
	if got := r.Changed(); !reflect.DeepEqual(got, want) || r.State("$new") != 3.0 {
		t.Errorf("changed = %v, want %v", got, want)
	}
	again := NewRuntime(testLibrary(t), r.Changed())
	if got := again.Field("login", "name"); got != "Ann" {
		t.Errorf("field = %v", got)
	}
}

const saveProgram = `root = Stack([save, status])
save = Button("Save", @Action([@Run(add), @Set($done, add.data.id), @Run(list), @ToAssistant("saved")]))
status = Text("is " + add.status + (add.error ? ": " + add.error : ""))
$done = null
add = Mutation("add", {title: "x", done: $done})
list = Query("list", {}, [])`

func TestMutation(t *testing.T) {
	r := NewRuntime(testLibrary(t), nil)
	r.Deliver(only(t, r.SetProgram(saveProgram, false)).ID, []any{}, nil)
	status := func() any { el, _ := find(r.Tree(), "status", ""); return el.Props["text"] }

	add := only(t, act(t, r, "save"))
	if !add.Mutation || add.Args["title"] != "x" || status() != "is loading" {
		t.Errorf("fetch = %+v, status %v", add, status())
	}
	if again := act(t, r, "save"); len(again) > 0 {
		t.Errorf("a second click ran %v", again)
	}
	effects := r.Deliver(add.ID, map[string]any{"id": 4}, nil)
	if r.State("$done") != 4.0 || status() != "is success" {
		t.Errorf("$done = %v, status %v", r.State("$done"), status())
	}
	if e, ok := effects[0].(Event); !ok || e.Type != EventMessage || e.Message != "saved" {
		t.Errorf("effects = %+v", effects)
	}
	if f := only(t, effects); f.Tool != "list" {
		t.Errorf("fetch = %+v", f)
	}

	add = only(t, act(t, r, "save"))
	if effects := r.Deliver(add.ID, nil, errors.New("disk full")); len(effects) > 0 || status() != "is error: disk full" {
		t.Errorf("after a failure: %v, status %v", effects, status())
	}
	if got := codes(r.Problems()); !slices.Equal(got, []string{"tool-error"}) {
		t.Errorf("problems = %v", got)
	}
	if r.Deliver(add.ID, 1, nil) != nil || status() != "is error: disk full" {
		t.Error("an answer was taken twice")
	}
}

func TestActions(t *testing.T) {
	lib := testLibrary(t)
	r := run(lib, `root = Stack([plain, rows, bad, stay])
$picked = []
$n = 1
plain = Button("Tell me more")
rows = Stack(@Each([1, 2], "i", @Each(["a", "b"], "i", Button("b" + i, @Set($picked, $picked + i)))))
bad = Stack(@Each([1, 2], "i", Button("Copy", @CopyToClipboard(i))))
stay = Button("Set", @Action([@Set($n, $n + 1), @Set($n, $n * 10), @Reset($picked)]))`)
	if e := act(t, r, "plain")[0].(Event); e.Type != EventMessage || e.Message != "Tell me more" {
		t.Errorf("event = %+v", e)
	}
	// The action of a row keeps the loop variables that it was written in.
	row, _ := find(r.Tree(), "rows", "")
	button := row.Props["children"].([]any)[1].([]any)[1].(*Element)
	r.Act(button.Props["action"].(*Plan), "", "")
	if got := r.State("$picked"); got != "b" {
		t.Errorf("$picked = %v", got)
	}
	// No row's action runs with a value that does not fit it.
	for _, b := range func() []any { el, _ := find(r.Tree(), "bad", ""); return el.Props["children"].([]any) }() {
		if got := r.Act(b.(*Element).Props["action"].(*Plan), "", ""); len(got) > 0 {
			t.Errorf("effects = %v", got)
		}
	}
	act(t, r, "stay")
	if r.State("$n") != 20.0 || !reflect.DeepEqual(r.State("$picked"), []any{}) {
		t.Errorf("$n = %v, $picked = %v", r.State("$n"), r.State("$picked"))
	}
}

func TestFunctionFailures(t *testing.T) {
	lib := testLibrary(t)
	number := Type{Kind: Number}
	lib.Functions["Fail"] = Func{Call: func(map[string]any) (any, error) { return nil, errors.New("no") }}
	lib.Functions["Panic"] = Func{Call: func(map[string]any) (any, error) { panic("oops") }}
	lib.Functions["Wrong"] = Func{Returns: &number, Call: func(map[string]any) (any, error) { return "x", nil }}
	lib.Functions["Ints"] = Func{Call: func(map[string]any) (any, error) { return []int{1, 2}, nil }}
	r := run(lib, `root = Stack([Text("" + @Fail() + @Panic() + @Wrong()), Text("" + @Count(@Ints()))])`)
	children := r.Tree().Props["children"].([]any)
	if children[0].(*Element).Props["text"] != "" || children[1].(*Element).Props["text"] != "2" {
		t.Errorf("tree = %s", toJSON(t, summarize(r, r.Tree())))
	}
	if got := codes(r.Problems()); !slices.Equal(got, []string{"runtime-error", "runtime-error", "runtime-error"}) {
		t.Errorf("problems = %v", r.Problems())
	}
}

// The host may change the arguments it is given, and what it delivered.
func TestHostDataIsNotShared(t *testing.T) {
	r := NewRuntime(testLibrary(t), nil)
	f := only(t, r.SetProgram("root = Stack([])\n$l = [1]\nq = Query(\"t\", {l: $l})", false))
	f.Args["l"].([]any)[0] = "changed"
	answer := []any{"a"}
	r.Deliver(f.ID, answer, nil)
	answer[0] = "changed"
	if !reflect.DeepEqual(r.State("$l"), []any{1.0}) || r.queries["q"].result.([]any)[0] != "a" {
		t.Errorf("state %v, result %v", r.State("$l"), r.queries["q"].result)
	}
}

func TestDoubts(t *testing.T) {
	src := "Here is your app:\nroot = Stack([search input, gone, note])\nsearch input = Text(\"a\")\nnote = null\nspare = 1\n"
	r := NewRuntime(testLibrary(t), nil)
	r.SetProgram(src, true)
	if got := r.Doubts(); got != nil {
		t.Errorf("while streaming: %v", got)
	}
	r.SetProgram(src, false)
	var got []string
	for _, p := range r.Doubts() {
		got = append(got, p.Code+" "+p.Statement)
	}
	want := []string{"not-a-statement ", "not-a-statement ", "unresolved gone", "unresolved search", "unused spare"}
	for _, w := range want {
		if !slices.Contains(got, w) {
			t.Errorf("no %q among %q", w, got)
		}
	}
}

// A row's template may be a statement of its own.
func TestTemplateStatement(t *testing.T) {
	src := `root = Stack(@Each(["a", "b"], "c", Stack([row, @Each([1, 2], "n", cell)])))
row = Text(c + label)
label = "!" + c
cell = Text(c + n)
c2 = 1`
	r := run(testLibrary(t), src)
	if got := r.Doubts(); len(got) != 1 || got[0].Statement != "c2" {
		t.Errorf("doubts = %v", got)
	}
	tree := toJSON(t, summarize(r, r.Tree()))
	for _, want := range []string{"a!a", "b!b", "a1", "a2", "b1", "b2"} {
		if !strings.Contains(tree, `"`+want+`"`) {
			t.Errorf("no %s in %s", want, tree)
		}
	}
	// A statement of that name is what other statements mean by it.
	r = run(testLibrary(t), `root = Stack(@Each(["a"], "c", row))
row = Text(c)
c = "statement"`)
	if tree := toJSON(t, summarize(r, r.Tree())); !strings.Contains(tree, `"statement"`) {
		t.Errorf("tree = %s", tree)
	}
	if got := run(testLibrary(t), "root = Stack([@Each([1], \"c\", Text(\"x\")), row])\nrow = Text(c)").Doubts(); len(got) != 1 || got[0].Code != "unresolved" {
		t.Errorf("outside of the loop: %v", got)
	}
}

func TestUnreadState(t *testing.T) {
	r := run(testLibrary(t), `root = Stack([Text("" + $n), Button("a", @Action([@Set($open, true), @Set($n, $from), @Reset($open)]))])
$open = false
$n = 0
$from = 1
</final>`)
	if got := r.Doubts(); len(got) != 1 || got[0].Code != "unread" || got[0].Statement != "$open" {
		t.Errorf("doubts = %v", got)
	}
}

// What an app does without a problem, and not as the user expects.
func TestSilentMistakes(t *testing.T) {
	lib := testLibrary(t)
	lib.Functions["Add"] = Func{Params: []Param{{Name: "list"}, {Name: "item"}}, Keeps: []int{0, 1},
		Call: func(args map[string]any) (any, error) { return args["list"], nil }}
	const head = "root = Stack([Text(\"\" + x), Button(\"a\", @Set($l, @Add($l, {name: \"n\", at: $n})))])\n$l = []\n$n = 1\n"
	for body, want := range map[string]string{
		`x = @Count($l.name)`:                         "",
		`x = @Count($l.nam)`:                          "misused",
		`x = @Count(@Filter($l, "done", "==", true))`: "misused",
		`x = @Count(@Each(rows, "r", r.name))` + "\n" + `rows = @Each($l, "i", {at: i.at})`: "misused",
		`x = @Count(@Each(rows, "r", r.at))` + "\n" + `rows = @Each($l, "i", {at: i.at})`:   "",
		`x = @First($l).id + $l.length`:         "",
		`x = twice($n + 1)` + "\ntwice = 2":     "not-a-function",
		`x = $sum` + "\n$sum = $n + 1":          "stale",
		`x = $n + $Count($l)`:                   "",
		`x = n + 1`:                             "unresolved",
		`x = @Count($n)`:                        "misused",
		`x = 2 * note` + "\nnote = Text(\"a\")": "misused",
	} {
		var got []string
		for _, p := range run(lib, head+body).Doubts() {
			got = append(got, p.Code)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s: %q, want %q", body, got, want)
		}
	}
}

// A bracket left open costs its own statement, not those after it.
func TestUnclosedStatement(t *testing.T) {
	src := "root = Stack([a, b])\na = Stack([Text(\"one\")\nb = Text(\"two\")\nc = Text(\n  \"three\"\n)"
	for _, streaming := range []bool{true, false} {
		r := NewRuntime(testLibrary(t), nil)
		r.SetProgram(src, streaming)
		if tree := toJSON(t, summarize(r, r.Tree())); !strings.Contains(tree, "one") || !strings.Contains(tree, "two") {
			t.Errorf("tree = %s", tree)
		}
	}
	var got []string
	for _, p := range run(testLibrary(t), src).Doubts() {
		got = append(got, p.Code+" "+p.Statement)
	}
	if !slices.Equal(got, []string{"unused c", "unclosed a"}) {
		t.Errorf("doubts = %q", got)
	}
	if merged := Merge(src, "a = Text(\"new\")"); !strings.Contains(merged, "two") || strings.Contains(merged, "one") {
		t.Errorf("merged = %s", merged)
	}
}
