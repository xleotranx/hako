package miniapp

import (
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xleotranx/hako/openui"

	"github.com/egoist/mygo/ui"
	"github.com/xleotranx/wada-kit/native"
)

type testHost struct {
	fetches []openui.Fetch
	events  []openui.Event
	changes int
}

func (h *testHost) Fetch(f openui.Fetch) { h.fetches = append(h.fetches, f) }
func (h *testHost) Event(e openui.Event) { h.events = append(h.events, e) }
func (h *testHost) Changed()             { h.changes++ }

// window is an app on screen.
type window struct {
	*ui.Tester
	t    *testing.T
	app  *App
	host *testHost
}

func open(t *testing.T, src string, state map[string]any) *window {
	t.Helper()
	w := &window{t: t, host: &testHost{}}
	w.app = New(w.host, state)
	w.app.SetProgram(src, false)
	w.Tester = ui.NewTester(func(c *ui.Context) {
		native.ApplyTheme(c)
		ui.Box(c).Fill().Background(native.PaletteFor(c).PanelBg).Children(func() { w.app.View(c, nil) })
	}, 640, 760)
	w.settle()
	return w
}

func (w *window) settle() {
	w.Frame()
	w.Advance(time.Second)
	w.Frame()
}

// press clicks the control of that name.
func (w *window) press(name string) {
	w.t.Helper()
	var a ui.AccessInfo
	ok := false
	for _, x := range w.AccessAll() {
		if x.Name == name && x.Role != ui.RoleText && x.Role != ui.RoleGroup && x.Role != ui.RoleColumnHeader {
			a, ok = x, true
			break
		}
	}
	if !ok {
		w.t.Fatalf("no control %q among %q", name, w.Texts())
	}
	w.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
	w.settle()
}

func (w *window) enter(name, s string) {
	w.t.Helper()
	w.press(name)
	w.Type(s)
	w.settle()
}

func (w *window) shows(texts ...string) {
	w.t.Helper()
	for _, s := range texts {
		if !w.HasText(s) {
			w.t.Errorf("%q is not on screen: %q", s, w.Texts())
		}
	}
}

// shot saves what is on screen, when MINIAPP_SHOTS names a folder for it.
func (w *window) shot(name string) {
	w.t.Helper()
	dir := os.Getenv("MINIAPP_SHOTS")
	if dir == "" {
		return
	}
	w.SetScale(2)
	w.settle()
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		w.t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, w.Image()); err != nil {
		w.t.Fatal(err)
	}
}

func source(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestGallery(t *testing.T) {
	w := open(t, source(t, "testdata/gallery.oui"), nil)
	if p := faults(w.app); len(p) > 0 {
		t.Errorf("problems: %v", p)
	}
	for _, tab := range []struct {
		name   string
		height int
	}{{"Content", 900}, {"Data", 1640}, {"Input", 980}} {
		w.SetSize(640, tab.height)
		w.settle()
		w.press(tab.name)
		w.Move(1, 1)
		w.shot("gallery-" + tab.name)
		w.SetDark(true)
		w.settle()
		w.shot("gallery-" + tab.name + "-dark")
		w.SetDark(false)
	}
}

func TestTasks(t *testing.T) {
	w := open(t, source(t, "examples/tasks.oui"), nil)
	w.shows("Add your first task", "0 of 1 done")
	w.press("Add")
	w.shows("This field is required")
	w.enter("New task", "Water the plants")
	w.press("Add")
	w.enter("New task", "Call Ann")
	w.Key(0, ui.KeyEnter)
	w.settle()
	w.shows("Water the plants", "Call Ann", "0 of 3 done")
	if w.HasText("This field is required") {
		t.Error("an empty form is wrong before it is submitted again")
	}
	w.press("Water the plants")
	w.shows("1 of 3 done")
	if w.HasText("Water the plants") {
		t.Error("a task that is done still shows as open")
	}
	w.press("All")
	w.shows("Water the plants")
	w.shot("tasks")

	// What the user did is still there when the app opens again.
	again := open(t, source(t, "examples/tasks.oui"), w.app.State())
	again.shows("Water the plants", "1 of 3 done")
}

func TestSpending(t *testing.T) {
	w := open(t, source(t, "examples/spending.oui"), nil)
	if p := faults(w.app); len(p) > 0 {
		t.Errorf("problems: %v", p)
	}
	w.shows("No expenses yet")
	for _, e := range []struct{ what, amount, kind string }{{"Coffee beans", "18.50", "Food"}, {"Train to Hue", "1042", "Travel"}, {"Desk lamp", "65", "Home"}} {
		w.press("Add expense")
		w.enter("What", e.what)
		w.enter("Amount", "")
		w.Key(ui.Cmd, ui.KeyA)
		w.Type(e.amount)
		w.settle()
		w.press("Kind")
		if err := w.ChooseMenuItem(e.kind); err != nil {
			w.press(e.kind)
		}
		w.settle()
		if e.kind == "Home" {
			w.shot("spending-dialog")
		}
		w.press("Add")
	}
	w.shows("Coffee beans", "$1,125.50", "$18.50", "Travel")
	w.shot("spending")
	w.press("Insights")
	w.SetDark(true)
	w.settle()
	w.shot("spending-insights-dark")
	w.SetDark(false)
	w.press("Entries")
	w.press("Delete")
	w.shows("Delete Coffee beans?", "$1,125.50")
	w.shot("spending-delete")
}

func TestTools(t *testing.T) {
	w := open(t, `root = App("Notes", [Form([Input("Title", $title)], "Save", @Action([@Run(add), @Run(notes), @Reset($title)])), Text("Saving: " + add.status), table, Button("Ask"), Button("Copy", @Copy(@Count(notes.rows) + " notes")), Button("Open", @OpenUrl("https://example.com")), Button("Bad", @OpenUrl("file:///etc/passwd"))])
$title = ""
notes = Query("notes.list", {}, {rows: []})
add = Mutation("notes.add", {title: $title})
table = Table([Col("Title", notes.rows.title)])`, nil)
	deliver := func(result any, err error) openui.Fetch {
		t.Helper()
		if len(w.host.fetches) == 0 {
			t.Fatal("nothing was fetched")
		}
		f := w.host.fetches[0]
		w.host.fetches = w.host.fetches[1:]
		w.app.Deliver(f.ID, result, err)
		w.settle()
		return f
	}
	deliver(map[string]any{"rows": []map[string]any{{"title": "First"}}}, nil)
	w.shows("First")
	w.enter("Title", "Second")
	w.press("Save")
	w.shows("Saving: loading")
	if f := deliver(map[string]any{"id": 2}, nil); f.Tool != "notes.add" || f.Args["title"] != "Second" || !f.Mutation {
		t.Errorf("fetch = %+v", f)
	}
	deliver(map[string]any{"rows": []map[string]any{{"title": "First"}, {"title": "Second"}}}, nil)
	w.shows("Second", "Saving: success")
	w.press("Copy")
	if got := w.Clipboard(); got != "2 notes" {
		t.Errorf("clipboard = %q", got)
	}
	w.press("Ask")
	if len(w.host.events) != 1 || w.host.events[0].Message != "Ask" {
		t.Errorf("events = %+v", w.host.events)
	}
	w.press("Open")
	w.press("Bad")
	if got := w.OpenedURLs(); len(got) != 1 || got[0] != "https://example.com" {
		t.Errorf("opened %q", got)
	}
}

// Data of any shape can be in any prop, and none may break the page.
func TestOddData(t *testing.T) {
	odd := []string{
		"null", `""`, "true", "-1", "0/0", "1e300 * 1e300", `"text"`, "[]", `[null, [1, ["a"]], {a: 1}, true]`, "{}", `{label: [1], value: {}}`,
		`[Text("x"), Series("s", [1, null, "b"]), Col("c", $x), Tab("t", $x), Item($x)]`, `@Set($x, 1)`, `"` + strings.Repeat("long ", 400) + `"`,
	}
	for name, k := range components {
		for _, given := range odd {
			args := make([]string, len(k.params))
			for i := range args {
				args[i] = "@First([data])" // what it gives is only known as the app runs
			}
			w := open(t, "root = App(\"t\", [Row(["+name+"("+strings.Join(args, ", ")+")]), Text(\"after\")])\n$x = 1\ndata = $x == 1 ? "+given+" : 0", nil)
			w.shows("after")
			w.SetSize(200, 300)
			w.settle()
		}
	}
}

// An app draws at every moment of its stream.
func TestStreaming(t *testing.T) {
	for _, path := range []string{"examples/tasks.oui", "examples/spending.oui", "testdata/gallery.oui"} {
		src := source(t, path)
		w := open(t, "", nil)
		for i := range src {
			if i%31 == 0 {
				w.app.SetProgram(src[:i], true)
				w.Frame()
			}
		}
		w.app.SetProgram(src, false)
		w.settle()
		if p := faults(w.app); len(p) > 0 {
			t.Errorf("%s: %v", path, p)
		}
	}
}

func TestNothingToDraw(t *testing.T) {
	open(t, "Sorry, I can't do that.", nil).shows("This app can't be shown")
}

func TestUnboundControls(t *testing.T) {
	w := open(t, `root = App("t", [a, b, date, pick, Text("$n is " + $n)])
a = Switch("Alerts", true)
b = NumberInput("Seats", $n, 1, 3)
date = DateInput("Due", null)
pick = Select("Size", [{label: "Small", value: 1}, {label: "Big", value: 2}], $n, "radio")
$n = 1`, nil)
	w.press("Alerts")
	if got := w.app.rt.Field("", "a"); got != false {
		t.Errorf("Alerts = %v", got)
	}
	w.press("Big")
	w.shows("$n is 2")
	w.press("Increase")
	w.shows("$n is 3")
	w.press("Choose a date")
	if got := w.app.rt.Field("", "date"); got != today().Format(time.DateOnly) {
		t.Errorf("Due = %v", got)
	}
}

func TestTableSorts(t *testing.T) {
	col := func(vals ...any) *openui.Element { return &openui.Element{Props: map[string]any{"values": vals}} }
	cols := []*openui.Element{col("b", nil, "A"), col(2.0, 10.0, 1.0)}
	for _, c := range []struct {
		by   ui.SortOrder
		want []int
	}{{ui.SortOrder{}, []int{0, 1, 2}}, {ui.SortOrder{Column: "a"}, []int{2, 0, 1}}, {ui.SortOrder{Column: "a", Descending: true}, []int{0, 2, 1}}, {ui.SortOrder{Column: "b"}, []int{2, 0, 1}}} {
		if got := sortedRows(cols, 3, c.by); !slices.Equal(got, c.want) {
			t.Errorf("%+v: %v, want %v", c.by, got, c.want)
		}
	}
}

func TestFunctions(t *testing.T) {
	now := today
	defer func() { today = now }()
	today = func() time.Time { return time.Date(2026, 2, 27, 0, 0, 0, 0, time.UTC) }
	a := New(&testHost{}, nil)
	for expr, want := range map[string]string{
		`@Money(1234.5)`: "$1,234.50", `@Money(-0.001)`: "$0.00", `@Money(-12, "eur")`: "-€12.00", `@Money(1500000, "VND")`: "1,500,000 ₫", `@Money(5, "CHF")`: "CHF 5.00",
		`@FormatNumber(1234567.891)`: "1,234,567.89", `@FormatNumber(2.5, 0)`: "3", `@FormatNumber(-1000)`: "-1,000",
		`@Round(@Pow(1.05, 10), 4) + ""`: "1.6289", `@FormatDate(@AddDays(@Today(), 2))`: "Mar 1, 2026", `@FormatDate("2026-01-31T10:00", "long")`: "Saturday, January 31", `@FormatDate("soon")`: "soon",
		`"" + @DaysUntil("2026-03-01")`: "2", `"" + @DaysUntil("2026-02-20")`: "-7",
		`"" + @Search($l, " B").id`: "2", `"" + @Search($l, "").id`: "1,2", `"" + @Search($l, "1").id`: "", `"" + @Search(["Ann", "Bo"], "AN")`: "Ann", `"" + @Append($l, {t: "c"}).id`: "1,2,3", `"" + @Append(null, "x")`: "x", `"" + @Remove($l, 1).t`: "b", `"" + @Remove(["a", "b"], "a")`: "b",
		`"" + @Update($l, 2, {t: "z"}).t`: "a,z", `"" + $l.t`: "a,b",
	} {
		a.SetProgram("root = App(\"t\", [Text("+expr+")])\n$l = [{id: 1, t: \"a\"}, {id: 2, t: \"b\"}]", false)
		got := ""
		if c := a.rt.Tree().Props["children"].([]any); len(c) > 0 {
			got = str(c[0].(*openui.Element), "text")
		}
		if got != want || len(a.Problems()) > 0 {
			t.Errorf("%s = %q, want %q; %v", expr, got, want, a.Problems())
		}
	}
}

func TestPrompt(t *testing.T) {
	plain, tools := Prompt(), Prompt(Tool{Signature: "notes.list() → {rows: {title}[]}", About: "The user's notes."})
	for name := range components {
		if !strings.Contains(plain, "\n- "+name+"(") {
			t.Errorf("no %s in the prompt", name)
		}
	}
	if strings.Contains(plain, "Mutation(") || !strings.Contains(tools, "- Query: notes.list()") {
		t.Error("tools are told of when there are none, or not when there are")
	}
	t.Logf("%d bytes", len(plain))
}

func TestDefaultsFromFunctions(t *testing.T) {
	w := open(t, `root = App("t", [Text("On " + $date)])
$date = @AddDays(@Today(), 0)`, nil)
	w.shows("On " + today().Format(time.DateOnly))
	if s := w.app.State(); len(s) > 0 {
		t.Errorf("a default is kept as the user's own: %v", s) // tomorrow's is another
	}
}

// Buttons of a row of a table stay on one line, inside it.
func TestTableButtons(t *testing.T) {
	w := open(t, `root = App("t", [Table([Col("Name", l.n), Col("Mail", l.n), Col("Firm", l.n), Col("", @Each(l, "x", Row([Button("Edit", @Set($n, 1)), Button("Delete", @Set($n, 2))])))]), Text("n" + $n)])
l = [{n: "Ann"}]
$n = 0`, nil)
	edit, _ := w.Access("Edit")
	remove, _ := w.Access("Delete")
	if edit.Bounds.Y != remove.Bounds.Y || edit.Bounds.H < 20 || remove.Bounds.X+remove.Bounds.W > 625 {
		t.Errorf("Edit at %v, Delete at %v", edit.Bounds, remove.Bounds)
	}
	w.press("Delete")
	w.shows("n2")
}

func TestCheck(t *testing.T) {
	for src, want := range map[string]struct {
		problem string // in one of the problems, or "" for none
		ok      bool
	}{
		"root = App(\"Hi\", [Text(\"a\")])": {"", true},
		"root = App(\"Hi\", [x])":           {"x", true},
		"root = App(\"Hi\", [Text(d.a)])\nd = Query(\"notes.list\", {}, {a: \"b\"})": {"no such tool", true},
		"Sorry, I can't build that.": {"", false},
		"":                           {"", false},
	} {
		problems, ok := Check(src)
		list := FixRequest(problems)
		if ok != want.ok || want.ok && (len(problems) > 0) != (want.problem != "") || !strings.Contains(list, want.problem) {
			t.Errorf("%q: ok = %v, %s", src, ok, list)
		}
	}
}

func TestHostHearsOfChanges(t *testing.T) {
	w := open(t, "root = App(\"Hi\", [Switch(\"Alerts\", $on)])\n$on = false", nil)
	before := w.host.changes
	w.press("Alerts")
	if w.host.changes == before || w.app.State()["$on"] != true || w.app.Title() != "Hi" {
		t.Errorf("changes = %d, state = %v, title = %q", w.host.changes-before, w.app.State(), w.app.Title())
	}
}

func TestListFunctions(t *testing.T) {
	w := open(t, `root = App("t", [Text("u " + @Join(@Unique(["b", "a", "", "b"]), ",")), Text("s " + @Streak(days) + @Streak(@Toggle(days, @Today())) + @Streak([])), Text("h " + @Has(days, @Today()) + @Has([{id: 2}], 2))])
days = [@AddDays(@Today(), -1), @AddDays(@Today(), -2), @AddDays(@Today(), -4)]`, nil)
	w.shows("u b,a")
	w.shows("s 230")
	w.shows("h falsetrue")
}

func TestExamplesHaveNoProblems(t *testing.T) {
	files, err := examples.ReadDir("examples")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		src, _ := examples.ReadFile("examples/" + f.Name())
		if problems, ok := Check(string(src)); !ok || len(problems) > 0 {
			t.Errorf("%s: %v", f.Name(), problems)
		}
	}
}

func TestFinish(t *testing.T) {
	const bad, good = `root = App("A", [list])`, `list = Text("here")`
	for name, c := range map[string]struct {
		reply   string
		quick   bool
		answers []string
		want    string // reviews, corrections and thoughts, in order
		ok      bool
	}{
		"fine, reviewed":       {bad + "\n" + good, true, []string{"// all is well, isn't it"}, "r", true},
		"mended by the review": {bad, true, []string{good}, "r", true},
		"mended at last":       {bad, true, []string{"", "", "", good}, "rcct", true},
		"never mended":         {bad, true, []string{"", "", "", ""}, "rcct", true},
		"thinks anyway":        {bad, false, []string{good}, "c", true},
		"thinks, and is fine":  {bad + "\n" + good, false, nil, "", true},
		"no app":               {"Sorry.", true, nil, "", false},
	} {
		got := ""
		_, ok := Finish("", c.reply, c.quick, func(_, request string, think bool) (string, error) {
			switch {
			case think:
				got += "t"
			case strings.HasPrefix(request, review):
				got += "r"
			default:
				got += "c"
			}
			return c.answers[len(got)-1], nil
		})
		if got != c.want || ok != c.ok {
			t.Errorf("%s: asked %q, ok = %v", name, got, ok)
		}
	}
}

// faults are the problems of an app, but for the controls of a gallery, which
// are there to be seen.
func faults(a *App) []openui.Problem {
	return slices.DeleteFunc(a.Problems(), func(p openui.Problem) bool { return p.Code == "unread" || p.Code == "dead-control" })
}

func TestChangeInARow(t *testing.T) {
	w := open(t, `root = App("t", [@Each($l, "i", Select("Size", ["S", "M"], i.size, "segmented", @Set($l, @Update($l, i.id, {size: $value})))), Button("Clear", @Set($l, @UpdateAll($l, {size: "L"}))), Text("now " + @Join($l.size, ","))])
$l = [{id: 1, size: "S"}]`, nil)
	if p := w.app.Problems(); len(p) > 0 {
		t.Errorf("problems: %v", p)
	}
	w.press("M")
	w.shows("now M")
	w.press("Clear")
	w.shows("now L")
	for src, want := range map[string]string{
		`NumberInput("Score", 0, 0, 10)`:      "dead-control",
		`Input("Name")`:                       "dead-control",
		`NumberInput("Score", $n, 0, 10)`:     "",
		`Tabs([Tab("a", [Text("b")])])`:       "",
		`Checkbox("a", true, @Copy("" + $n))`: "",
		`Column(@Each($l, "i", Card("Title " + i.a, [Text("a")]))), Button("a", @Set($l, [{a: 1}]))`: "misusedmisused",
		`Text("" + @Count(@Filter([{a: ""}], "a", "contains", "")))`:                                 "misused",
		`Button("a", @Set($gone, 1))`:                                       "unread",
		`Button("a", @Set($l, @Remove($l, 1))), Text("" + @Count($l))`:      "misused",
		`Button("a", @Set($l, @Append($l, {a: 1}))), Text("" + @Count($l))`: "",
	} {
		problems, _ := Check("root = App(\"t\", [" + src + ", Text(\"\" + $n)])\n$n = 0\n$l = []")
		got := ""
		for _, p := range problems {
			got += p.Code
		}
		if got != want {
			t.Errorf("%s: %q, want %q: %v", src, got, want, problems)
		}
	}
}
