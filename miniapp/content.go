package miniapp

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/xleotranx/hako/openui"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/xleotranx/wada-kit/native"
)

func (v *view) text(c *ui.Context, el *openui.Element) {
	t := ui.Text(c, str(el, "text"))
	switch el.Props["style"] {
	case "title":
		t.FontSize(20).FontWeight(600)
	case "heading":
		t.FontSize(15).FontWeight(600)
	case "strong":
		t.FontWeight(600)
	case "muted":
		t.TextColor(v.pal.Muted)
	case "caption":
		t.FontSize(12).TextColor(v.pal.Muted)
	}
	if tone := el.Props["tone"]; tone != nil && tone != "neutral" {
		t.TextColor(v.tone(tone))
	}
}

func (v *view) markdown(c *ui.Context, el *openui.Element) {
	theme := native.MarkdownTheme(v.pal)
	markdown.View(c, str(el, "text"), &markdown.Options{Theme: &theme}).FillWidth()
}

func (v *view) badge(c *ui.Context, el *openui.Element) {
	color, back := v.tone(el.Props["tone"]), v.pal.Selected
	if color != v.pal.Muted {
		back = color.Alpha(.12)
	} else {
		color = v.pal.Text
	}
	ui.Row(c).AlignSelf(ui.Start).Padding(2, 8).Radius(20).Background(back).Children(func() {
		ui.Text(c, str(el, "text")).FontSize(12).FontWeight(500).TextColor(color).NoWrap()
	})
}

func (v *view) callout(c *ui.Context, el *openui.Element) {
	color := v.tone(cmp.Or(el.Props["tone"], any("accent")))
	ui.Column(c).FillWidth().Padding(12, 14).Gap(2).Radius(10).Background(color.Alpha(.08)).Border(1, color.Alpha(.3)).Children(func() {
		if title := str(el, "title"); title != "" {
			ui.Text(c, title).FontWeight(600).TextColor(color)
		}
		ui.Text(c, str(el, "text"))
	})
}

func (v *view) metric(c *ui.Context, el *openui.Element) {
	value := str(el, "value")
	if n, ok := el.Props["value"].(float64); ok {
		value = grouped(n, 2, false)
	}
	v.box(c).Gap(4).Children(func() {
		ui.Text(c, str(el, "label")).FontSize(12.5).TextColor(v.pal.Muted)
		ui.Text(c, value).FontSize(22).FontWeight(600)
		if note := str(el, "note"); note != "" {
			ui.Text(c, note).FontSize(12).TextColor(v.tone(el.Props["tone"]))
		}
	})
}

func (v *view) progress(c *ui.Context, el *openui.Element) {
	share := 0.0
	if hi := num(el, "max", 100); hi > 0 {
		share = min(max(num(el, "value", 0)/hi, 0), 1)
	}
	label := str(el, "label")
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		if label != "" {
			ui.Row(c).FillWidth().Justify(ui.SpaceBetween).Children(func() {
				ui.Text(c, label).FontSize(12.5).TextColor(v.pal.Muted)
				ui.Text(c, grouped(share*100, 0, false)+"%").FontSize(12.5).TextColor(v.pal.Muted)
			})
		}
		ui.Progress(c, share).FillWidth().Label(cmp.Or(label, "Progress"))
	})
}

func (v *view) empty(c *ui.Context, el *openui.Element) {
	v.nothing(c, str(el, "title"), str(el, "message"))
}

func (v *view) nothing(c *ui.Context, title, message string) {
	ui.Column(c).FillWidth().Padding(22, 12).Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).TextColor(v.pal.Muted)
		if message != "" {
			ui.Text(c, message).FontSize(12.5).TextColor(v.pal.Muted)
		}
	})
}

func (v *view) link(c *ui.Context, el *openui.Element) {
	url := str(el, "url")
	if !ui.SafeToOpen(url) {
		ui.Text(c, str(el, "label"))
		return
	}
	ui.Link(c, str(el, "label"), url).AlignSelf(ui.Start)
}

func (v *view) list(c *ui.Context, el *openui.Element) {
	items := flat(el.Props["items"])
	col := v.sheet(c).Clip().Dividers(1, v.pal.Hairline)
	col.Children(func() {
		if len(items) == 0 {
			v.nothing(c, cmp.Or(str(el, "empty"), "Nothing here yet"), "")
		}
		v.children(c, items)
	})
}

func (v *view) item(c *ui.Context, el *openui.Element) {
	row := ui.Row(c).FillWidth().Padding(10, 14).Gap(10).AlignItems(ui.Center)
	if plan := el.Props["onClick"]; plan != nil {
		row.Role(ui.RoleButton).Label(str(el, "title")).Focusable().Cursor(ui.CursorPointer)
		if row.Hovered() {
			row.Background(v.pal.Hover)
		}
		if row.Clicked() {
			v.act(c, plan)
		}
	}
	row.Children(func() {
		ui.Column(c).Width(0).Grow(1).Gap(2).Children(func() {
			ui.Text(c, str(el, "title")).FontWeight(500)
			if s := str(el, "subtitle"); s != "" {
				ui.Text(c, s).FontSize(12.5).TextColor(v.pal.Muted)
			}
		})
		if trailing := flat(el.Props["trailing"]); len(trailing) > 0 {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
				for i, x := range trailing {
					ui.Column(c.Key(i)).Shrink(0).Children(func() { v.draw(c, x) })
				}
			})
		}
	})
}

// cellText writes one value of a table's column.
func cellText(x any, col *openui.Element) string {
	if x == nil {
		return "–"
	}
	switch col.Props["format"] {
	case "number":
		return grouped(openui.ToNumber(x), 2, false)
	case "money":
		return money(openui.ToNumber(x), str(col, "currency"))
	case "percent":
		return grouped(openui.ToNumber(x), 1, false) + "%"
	case "date":
		return readableDate(x, false)
	}
	switch x := x.(type) {
	case bool:
		if x {
			return "Yes"
		}
		return "No"
	case float64:
		if col.Props["format"] == nil {
			return grouped(x, 2, false)
		}
	}
	return openui.ToText(x)
}

const (
	rowHeight   = 36
	visibleRows = 10 // more scroll in the table
)

type tableState struct {
	list ui.ListState
	sort ui.SortOrder
}

func (v *view) table(c *ui.Context, el *openui.Element) {
	cols := elements(el.Props["columns"], "Col")
	var heads []ui.TableColumn
	rows := 0
	for i, col := range cols {
		vals := values(col.Props["values"])
		rows = max(rows, len(vals))
		head := ui.TableColumn{Title: str(col, "label"), ID: string(rune('a' + i)), Sortable: true, MinWidth: 60}
		controls, numbers := len(vals) > 0, len(vals) > 0
		for _, x := range vals {
			switch x.(type) {
			case nil:
			case *openui.Element:
				numbers = false
			case float64:
				controls = false
			default:
				controls, numbers = false, false
			}
		}
		switch f := col.Props["format"]; {
		case controls:
			head.Sortable, head.Width = false, controlsWidth(vals)
		case numbers && f != "text" || f == "number" || f == "money" || f == "percent":
			head.Align = ui.End
		}
		heads = append(heads, head)
	}
	box := v.sheet(c).Clip()
	state := ui.Local(box, "table", func() tableState { return tableState{} })
	box.Children(func() {
		if rows == 0 || len(cols) == 0 {
			v.nothing(c, cmp.Or(str(el, "empty"), "Nothing here yet"), "")
			return
		}
		order := sortedRows(cols, rows, state.sort)
		at := func(row, col int) any {
			if vals := values(cols[col].Props["values"]); order[row] < len(vals) {
				return vals[order[row]]
			}
			return nil
		}
		state.list.Sort, state.list.RowHeight = &state.sort, rowHeight
		state.list.Key = func(row int) any { return order[row] }
		ui.Table(c, &state.list, heads, rows, func(row, col int) {
			x := at(row, col)
			if _, ok := x.(*openui.Element); ok {
				ui.Row(c).FillWidth().FillHeight().AlignItems(ui.Center).Children(func() {
					v.inTable = true
					ui.Column(c).FillWidth().Children(func() { v.draw(c, x) })
					v.inTable = false
				})
				return
			}
			ui.Text(c, cellText(x, cols[col])).SingleLine()
		}).FillWidth().Height(float32(min(rows, visibleRows)+1) * rowHeight)
	})
}

// controlsWidth is about how wide a column of components has to be.
func controlsWidth(vals []any) float32 {
	var of func(x any) float32
	of = func(x any) float32 {
		el, ok := x.(*openui.Element)
		if !ok {
			return 0
		}
		switch el.Type {
		case "Button":
			return labelWidth([]string{str(el, "label")}) + 26
		case "Badge":
			return labelWidth([]string{str(el, "text")}) + 12
		case "Row":
			w := float32(0)
			for _, x := range flat(el.Props["children"]) {
				w += of(x) + 4
			}
			return w
		}
		return 120
	}
	widest := float32(90)
	for _, x := range vals[:min(len(vals), 100)] {
		widest = max(widest, of(x)+20)
	}
	return min(widest, 320)
}

// amount is text that stands for a number: $1,200, 15%, 3.5 kg.
var amount = regexp.MustCompile(`^[^\d.,-]{0,4}(-?)[^\d.,-]{0,4}(\d[\d,]*(?:\.\d+)?)\s*[^\d\s.,-]{0,6}$`)

// sortNumber is the number that x sorts by, if it is one or stands for one.
func sortNumber(x any) (float64, bool) {
	if n, ok := x.(float64); ok {
		return n, true
	}
	s, _ := x.(string)
	m := amount.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, false
	}
	n, err := strconv.ParseFloat(m[1]+strings.ReplaceAll(m[2], ",", ""), 64)
	return n, err == nil
}

// sortedRows returns the rows in the order that the user chose.
func sortedRows(cols []*openui.Element, rows int, by ui.SortOrder) []int {
	order := make([]int, rows)
	for i := range order {
		order[i] = i
	}
	if by.Column == "" {
		return order
	}
	i := int([]rune(by.Column)[0] - 'a')
	if i < 0 || i >= len(cols) {
		return order
	}
	vals := values(cols[i].Props["values"])
	get := func(row int) any {
		if row < len(vals) {
			return vals[row]
		}
		return nil
	}
	slices.SortStableFunc(order, func(a, b int) int {
		x, y := get(a), get(b)
		if (x == nil) != (y == nil) { // what is missing goes last either way
			if x == nil {
				return 1
			}
			return -1
		}
		n, xn := sortNumber(x)
		m, yn := sortNumber(y)
		var c int
		if xn && yn {
			c = cmp.Compare(n, m)
		} else {
			c = strings.Compare(strings.ToLower(openui.ToText(x)), strings.ToLower(openui.ToText(y)))
		}
		if by.Descending {
			return -c
		}
		return c
	})
	return order
}
