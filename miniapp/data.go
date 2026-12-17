package miniapp

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ChecklistPrompt and TablePrompt ask the model for the data of an app alone,
// which is quicker than the app, and which FromData makes the app of.
const (
	ChecklistPrompt = `Extract every actionable task or step from the user's text as JSON only:
{"title":"2-4 words for what it is about","items":[{"text":"...","checked":false}]}
Write in the language of the text. Output valid JSON only with no markdown fences or commentary.`
	TablePrompt = `Extract structured rows and columns from the user's text as JSON only:
{"title":"2-4 words for what it is about","columns":["Col1","Col2"],"rows":[["v1","v2"]]}
Write in the language of the text. Output valid JSON only with no markdown fences or commentary.`
)

// Task is a line of a checklist.
type Task struct {
	Text    string `json:"text"`
	Checked bool   `json:"checked"`
}

// Data is what the prompts ask for: a checklist's items, or a table.
type Data struct {
	Title   string   `json:"title"`
	Items   []Task   `json:"items"`
	Columns []string `json:"columns"`
	Rows    [][]any  `json:"rows"`
}

// ParseData reads the JSON in a reply, and reports whether there is data.
func ParseData(reply string) (Data, bool) {
	for i, c := range reply { // past an introduction or a code fence
		if c != '{' {
			continue
		}
		var d Data
		if json.NewDecoder(strings.NewReader(reply[i:])).Decode(&d) == nil && (len(d.Items) > 0 || len(d.Columns) > 0) {
			return d, true
		}
	}
	return Data{}, false
}

// Program writes the app that shows d and lets the user change it.
func (d Data) Program() string {
	if len(d.Columns) > 0 {
		return d.table()
	}
	return d.checklist()
}

func (d Data) checklist() string {
	type item struct {
		ID   int    `json:"id"`
		Text string `json:"text"`
		Done bool   `json:"done"`
	}
	items := make([]item, 0, len(d.Items))
	for i, t := range d.Items {
		items = append(items, item{i + 1, strings.TrimSpace(t.Text), t.Checked})
	}
	return `root = App(` + literal(d.name("Checklist")) + `, [progress, list, add, copy])
$items = ` + literal(items) + `
$text = ""
done = @Count(@Filter($items, "done", "==", true))
progress = Progress(done, @Max([@Count($items), 1]), done + " of " + @Count($items) + " done")
list = @Count($items) > 0 ? Card(@Each($items, "item", Row([Checkbox(item.text, item.done, @Set($items, @Update($items, item.id, {done: !item.done}))), Button("Delete", @Set($items, @Remove($items, item.id)), "ghost")], "between"))) : Empty("Nothing here yet")
add = Form([Input("New item", $text, "", "text", {required: true})], "Add", @Action([@Set($items, @Append($items, {text: $text, done: false})), @Reset($text)]))
copy = Button("Copy as Markdown", @Copy(@Join(@Each($items, "item", "- [" + (item.done ? "x" : " ") + "] " + item.text), "\n")), "secondary")
`
}

// searchFrom is how many rows make a table worth searching.
const searchFrom = 8

func (d Data) table() string {
	rows := make([]map[string]any, 0, len(d.Rows))
	for i, cells := range d.Rows {
		row := map[string]any{"id": i + 1}
		for j := range d.Columns {
			row[cell(j)] = ""
			if j < len(cells) && cells[j] != nil {
				row[cell(j)] = cells[j]
			}
		}
		rows = append(rows, row)
	}
	var cols, names, inputs, fields, vars, state strings.Builder
	for j, name := range d.Columns {
		f := cell(j)
		fmt.Fprintf(&cols, "Col(%s, shown.%s), ", literal(name), f)
		fmt.Fprintf(&names, "%q, ", f)
		rule := ""
		if j == 0 {
			rule = `, "", "text", {required: true}`
		}
		fmt.Fprintf(&inputs, "Input(%s, $%s%s), ", literal(name), f, rule)
		fmt.Fprintf(&fields, "%s: $%s, ", f, f)
		fmt.Fprintf(&vars, "$%s, ", f)
		fmt.Fprintf(&state, "$%s = \"\"\n", f)
	}
	list := func(b *strings.Builder) string { return strings.TrimSuffix(b.String(), ", ") }
	parts := "table, buttons, dialog"
	if len(rows) >= searchFrom {
		parts = "search, " + parts
	}
	src := `root = App(` + literal(d.name("Table")) + `, [` + parts + `])
$rows = ` + literal(rows) + `
$find = ""
$adding = false
` + state.String() + `shown = @Search($rows, $find)
table = Table([` + cols.String() + `Col("", @Each(shown, "row", Button("Delete", @Set($rows, @Remove($rows, row.id)), "ghost")))], "Nothing here")
buttons = Row([Button("Add row", @Set($adding, true)), Button("Copy as CSV", @Copy(@Csv($rows, [` + list(&names) + `], ` + literal(d.Columns) + `)), "secondary")], "start")
dialog = Dialog("New row", [form], $adding)
form = Form([` + list(&inputs) + `], "Add", @Action([@Set($rows, @Append($rows, {` + list(&fields) + `})), @Reset(` + list(&vars) + `), @Set($adding, false)]))
`
	if len(rows) >= searchFrom {
		src += "search = Input(\"Search\", $find, \"\", \"search\")\n"
	}
	return src
}

func (d Data) name(fallback string) string {
	if t := strings.TrimSpace(d.Title); t != "" {
		return t
	}
	return fallback
}

// cell names the field of a column.
func cell(i int) string { return fmt.Sprintf("col%d", i+1) }

// literal writes v as a program does, which takes JSON.
func literal(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "null" // plain data always encodes
	}
	return string(b)
}
