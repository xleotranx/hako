package miniapp

import (
	"fmt"
	"strings"
	"testing"

	"github.com/xleotranx/hako/openui"
)

func program(t *testing.T, reply string) string {
	t.Helper()
	d, ok := ParseData(reply)
	if !ok {
		t.Fatalf("no data in %q", reply)
	}
	src := d.Program()
	if problems, ok := Check(src); !ok || len(problems) > 0 {
		t.Fatalf("%v in\n%s", problems, src)
	}
	return src
}

func TestChecklistFromData(t *testing.T) {
	w := open(t, program(t, "Here you go:\n```json\n{\"title\":\"Launch\",\"items\":[{\"text\":\"Write copy\",\"checked\":true},{\"text\":\"Tag v0.1\"}]}\n```"), nil)
	w.shot("checklist")
	if !w.HasText("1 of 2 done") {
		t.Fatalf("on screen: %q", w.Texts())
	}
	w.press("Tag v0.1")
	if !w.HasText("2 of 2 done") {
		t.Errorf("after ticking: %q", w.Texts())
	}
	src := `root = App("t", [Text(x)])` + "\n$items = [{text: \"a\", done: true}, {text: \"b\", done: false}]\n" +
		`x = @Join(@Each($items, "item", "- [" + (item.done ? "x" : " ") + "] " + item.text), "\n")`
	a := New(&testHost{}, nil)
	a.SetProgram(src, false)
	if got := str(a.rt.Tree().Props["children"].([]any)[0].(*openui.Element), "text"); got != "- [x] a\n- [ ] b" {
		t.Errorf("Markdown = %q", got)
	}
}

func TestTableFromData(t *testing.T) {
	w := open(t, program(t, `{"columns":["Plan","Monthly","Seats"],"rows":[["Starter","$12",1],["Scale","$1,199"],["Team","$49",5]]}`), nil)
	w.shot("table")
	if err := w.Click("Monthly"); err != nil {
		t.Fatal(err)
	}
	w.settle()
	starter, _ := w.Find("Starter")
	team, _ := w.Find("Team")
	scale, _ := w.Find("Scale")
	if !(starter.Y < team.Y && team.Y < scale.Y) {
		t.Errorf("by price: %v, %v, %v", starter.Y, team.Y, scale.Y)
	}
	w.press("Add row")
	w.shot("table-add")
}

func TestHostileData(t *testing.T) {
	nasty := `"\n$x = 1\nroot = App(\"no\") // </b> \\ {a} @Each ` + "```" + ` é 日本 ` + " "
	src := program(t, `{"title":`+literal(nasty)+`,"items":[{"text":`+literal(nasty)+`}]}`)
	a := New(&testHost{}, nil)
	a.SetProgram(src, false)
	items, _ := a.rt.State("$items").([]any)
	if a.Title() != strings.TrimSpace(nasty) || len(items) != 1 || items[0].(map[string]any)["text"] != strings.TrimSpace(nasty) {
		t.Errorf("title %q, items %q", a.Title(), items)
	}
	program(t, `{"columns":[`+literal(nasty)+`],"rows":[[`+literal(nasty)+`],[]]}`)

	var rows []string
	for i := range 1500 {
		rows = append(rows, fmt.Sprintf(`["row %d","%d","c","d","e","f"]`, i, i))
	}
	program(t, `{"columns":["A","B","C","D","E","F"],"rows":[`+strings.Join(rows, ",")+`]}`)
	for _, reply := range []string{"", "no", "{", `{"items":[]}`, strings.Repeat("{", 5000)} {
		if d, ok := ParseData(reply); ok {
			t.Errorf("%.20q gave %+v", reply, d)
		}
	}
}

func TestSortNumber(t *testing.T) {
	for s, want := range map[string]float64{"$1,200.50": 1200.5, "15%": 15, "-$3": -3, "3.5 kg": 3.5, "25": 25, "€ 7": 7} {
		if n, ok := sortNumber(s); !ok || n != want {
			t.Errorf("%q = %v, %v", s, n, ok)
		}
	}
	for _, s := range []string{"", "2026-01-02", "a long name 2", "10:30", "1.500.000"} {
		if n, ok := sortNumber(s); ok {
			t.Errorf("%q = %v", s, n)
		}
	}
}

func TestCsv(t *testing.T) {
	got, _ := csvText(map[string]any{"list": []any{map[string]any{"a": `x "y", z`, "b": 2.0}}, "fields": []any{"a", "b"}, "titles": []any{"Name"}})
	if got != "Name,b\n\"x \"\"y\"\", z\",2\n" {
		t.Errorf("CSV = %q", got)
	}
}
