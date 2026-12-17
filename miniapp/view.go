package miniapp

import (
	"fmt"
	"slices"

	"github.com/xleotranx/hako/openui"

	"github.com/egoist/mygo/ui"
	"github.com/xleotranx/wada-kit/native"
)

// gap is the room between the parts of a page, in DIPs.
const gap = 14

// view draws one frame of an app. A prop that depends on data may hold
// anything, so every component reads its props with the methods here.
type view struct {
	app     *App
	t       *ui.Theme
	pal     native.Palette
	form    *form // around what is drawn, or nil
	inCard  bool  // a card is around what is drawn, so a chart needs none
	inTable bool  // in a cell of a table, where a row has one line
	// stretch tells that what is drawn next is a cell, whose box fills it.
	stretch bool
}

// draw draws one value: a component, or text.
func (v *view) draw(c *ui.Context, x any) {
	el, ok := x.(*openui.Element)
	if !ok {
		if x != nil {
			ui.Text(c, openui.ToText(x))
		}
		return
	}
	if k := components[el.Type]; k != nil && k.draw != nil {
		k.draw(v, c, el)
	}
}

// children draws a list, nested lists in their place. Each keeps its identity
// as others come and go, by its type and the statement it was written as.
func (v *view) children(c *ui.Context, x any) {
	v.stretch = false
	seen := map[string]int{}
	for _, x := range flat(x) {
		c.Key(v.identity(x, seen))
		v.draw(c, x)
	}
}

func (v *view) identity(x any, seen map[string]int) string {
	id := "text"
	if el, ok := x.(*openui.Element); ok {
		id = el.Type + " " + el.Statement
	}
	seen[id]++
	return fmt.Sprint(id, " ", seen[id])
}

// flat returns what there is to draw in a list, which may hold others.
func flat(x any) []any {
	items, ok := x.([]any)
	if !ok {
		items = []any{x}
	}
	var out []any
	for _, x := range items {
		if inner, ok := x.([]any); ok {
			out = append(out, flat(inner)...)
		} else if x != nil {
			out = append(out, x)
		}
	}
	return out
}

// elements returns the components of one type in a list.
func elements(x any, kind string) []*openui.Element {
	var out []*openui.Element
	for _, x := range flat(x) {
		if el, ok := x.(*openui.Element); ok && el.Type == kind {
			out = append(out, el)
		}
	}
	return out
}

func str(el *openui.Element, prop string) string {
	if _, ok := el.Props[prop].(*openui.Element); ok {
		return ""
	}
	return openui.ToText(el.Props[prop])
}

func values(x any) []any {
	out, _ := x.([]any)
	return out
}

func num(el *openui.Element, prop string, otherwise float64) float64 {
	if x := el.Props[prop]; x != nil {
		return openui.ToNumber(x)
	}
	return otherwise
}

// tone is the color of a tone, as text or a mark.
func (v *view) tone(name any) ui.Color {
	switch name {
	case "accent":
		return v.pal.Orange
	case "success":
		return v.pal.GreenBadge
	case "warning":
		return v.pal.Warning
	case "danger":
		return v.pal.Danger
	}
	return v.pal.Muted
}

// value is what a control shows: its $variable, what the user entered, or
// what the program gives it.
func (v *view) value(el *openui.Element) any {
	x := el.Props["value"]
	if b, ok := x.(openui.Binding); ok {
		return v.app.rt.State(string(b))
	}
	if entered := v.app.rt.Field("", fieldName(el)); entered != nil && el.Props["onChange"] == nil {
		return entered
	}
	return x
}

func fieldName(el *openui.Element) string {
	if el.Statement != "" {
		return el.Statement
	}
	return str(el, "label")
}

// change takes what the user entered. A control with neither a $variable nor
// an action keeps it as a field of the page.
func (v *view) change(c *ui.Context, el *openui.Element, x any) {
	onChange := el.Props["onChange"]
	if b, ok := el.Props["value"].(openui.Binding); ok {
		v.app.carry(v.app.rt.Write(string(b), x))
	} else if onChange == nil {
		v.app.carry(v.app.rt.WriteField("", fieldName(el), el.Type, x))
	}
	if onChange != nil {
		v.app.carry(v.app.rt.Write("$value", x)) // for the action to keep
		v.act(c, onChange)
	}
	c.Invalidate() // what was drawn before it may show it
}

// act runs an action prop, if it has one.
func (v *view) act(c *ui.Context, x any) {
	if p, ok := x.(*openui.Plan); ok {
		v.app.carry(v.app.rt.Act(p, "", ""))
		c.Invalidate()
	}
}

func (v *view) root(c *ui.Context, el *openui.Element) {
	ui.Column(c).FillWidth().Gap(gap).Children(func() {
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Width(0).Grow(1).Gap(2).Children(func() {
				ui.Text(c, str(el, "title")).FontSize(20).FontWeight(600)
				if s := str(el, "subtitle"); s != "" {
					ui.Text(c, s).FontSize(13).TextColor(v.pal.Muted)
				}
			})
			if v.app.rt.Loading() {
				ui.Spinner(c).Label("Loading")
			}
		})
		v.children(c, el.Props["children"])
	})
}

func (v *view) column(c *ui.Context, el *openui.Element) {
	ui.Column(c).FillWidth().Gap(10).Children(func() { v.children(c, el.Props["children"]) })
}

// small are the components that keep their own width in a row.
var small = []string{"Button", "Badge", "Link"}

// keepsWidth reports whether x is as wide as what it holds, as a button is.
func keepsWidth(x any) bool {
	el, ok := x.(*openui.Element)
	if !ok {
		return false
	}
	if el.Type == "Row" {
		return !slices.ContainsFunc(flat(el.Props["children"]), func(x any) bool { return !keepsWidth(x) })
	}
	return slices.Contains(small, el.Type)
}

// widths are the least widths of the components that a row wraps for.
var widths = map[string]float32{
	"Card": 220, "Column": 160, "Metric": 120, "Table": 260, "List": 220, "Form": 220,
	"BarChart": 260, "LineChart": 260, "PieChart": 240,
	"Input": 130, "NumberInput": 110, "Select": 120, "DateInput": 130, "Slider": 130,
}

func (v *view) row(c *ui.Context, el *openui.Element) {
	items := flat(el.Props["children"])
	row := ui.Row(c).Gap(10)
	fields, wide := false, false
	for _, x := range items {
		if el, ok := x.(*openui.Element); ok {
			fields = fields || slices.Contains([]string{"Input", "NumberInput", "Select", "DateInput", "Slider"}, el.Type)
			wide = wide || widths[el.Type] > 0
		}
	}
	align := ui.Center
	switch {
	case fields:
		align = ui.End // buttons line up with the controls, under their labels
	case wide:
		align = ui.Stretch
	}
	row.AlignItems(align)
	if !keepsWidth(el) {
		row.FillWidth()
	}
	if v.inTable {
		row.Gap(4)
	} else if wide || keepsWidth(el) {
		row.Wrap()
	}
	packed := true
	switch el.Props["justify"] {
	case "start":
	case "center":
		row.Justify(ui.Center)
	case "end":
		row.Justify(ui.End)
	case "between":
		row.Justify(ui.SpaceBetween)
	default:
		packed = false
	}
	row.Children(func() {
		seen := map[string]int{}
		for _, x := range items {
			cell := ui.Column(c.Key(v.identity(x, seen)))
			least := float32(0)
			if el, ok := x.(*openui.Element); ok {
				least = widths[el.Type]
			}
			if packed && least == 0 || keepsWidth(x) {
				cell.Shrink(0).MaxWidthPercent(100)
			} else {
				cell.Grow(1).Basis(least).MinWidth(0)
			}
			cell.Children(func() { v.cell(c, x) })
		}
	})
}

func (v *view) grid(c *ui.Context, el *openui.Element) {
	items := flat(el.Props["children"])
	columns := int(min(max(num(el, "columns", float64(min(len(items), 3))), 1), 6))
	least := float32(130)
	for _, x := range items {
		if el, ok := x.(*openui.Element); ok {
			least = max(least, widths[el.Type])
		}
	}
	grid := ui.Grid(c).FillWidth().Gap(10)
	if w := grid.Bounds().W; w > 0 { // of the last frame
		columns = max(1, min(columns, int((w+10)/(least+10))))
	}
	grid.Columns(columns).Children(func() {
		seen := map[string]int{}
		for _, x := range items {
			ui.Column(c.Key(v.identity(x, seen))).MinWidth(0).Children(func() { v.cell(c, x) })
		}
	})
}

// cell draws what fills a cell of a row or a grid.
func (v *view) cell(c *ui.Context, x any) {
	v.stretch = true
	v.draw(c, x)
	v.stretch = false
}

// sheet is the surface of cards, lists and tables.
func (v *view) sheet(c *ui.Context) ui.Element {
	e := ui.Column(c).FillWidth().Shrink(0).Radius(10).Background(v.pal.DetailBg).Border(1, v.pal.Hairline)
	if v.stretch {
		e.FillHeight()
	}
	return e
}

func (v *view) box(c *ui.Context) ui.Element { return v.sheet(c).Padding(14).Gap(10) }

// heading is the title of a card or a chart, if it has one.
func (v *view) heading(c *ui.Context, title, subtitle string) {
	if title == "" && subtitle == "" {
		return
	}
	ui.Column(c).FillWidth().Gap(2).Children(func() {
		if title != "" {
			ui.Text(c, title).FontWeight(600)
		}
		if subtitle != "" {
			ui.Text(c, subtitle).FontSize(12.5).TextColor(v.pal.Muted)
		}
	})
}

func (v *view) card(c *ui.Context, el *openui.Element) {
	v.box(c).Children(func() {
		around := v.inCard
		v.inCard = true
		defer func() { v.inCard = around }()
		v.heading(c, str(el, "title"), str(el, "subtitle"))
		v.children(c, el.Props["children"])
	})
}

func (v *view) tabs(c *ui.Context, el *openui.Element) {
	tabs := elements(el.Props["tabs"], "Tab")
	if len(tabs) == 0 {
		return
	}
	col := ui.Column(c).FillWidth().Gap(gap)
	binding, bound := el.Props["value"].(openui.Binding)
	chosen := ui.Local(col, "tab", func() string { return str(el, "value") })
	if bound {
		*chosen = openui.ToText(v.app.rt.State(string(binding)))
	}
	col.Children(func() {
		labels := make([]string, len(tabs))
		for i, tab := range tabs {
			labels[i] = str(tab, "label")
		}
		i := max(slices.Index(labels, *chosen), 0)
		if ui.Tabs(c, &i, labels...).Changed() {
			*chosen = labels[i]
			if bound {
				v.app.carry(v.app.rt.Write(string(binding), labels[i]))
			}
			c.Invalidate()
		}
		ui.Column(c.Key(labels[i])).FillWidth().Gap(gap).Children(func() { v.children(c, tabs[i].Props["children"]) })
	})
}

func (v *view) section(c *ui.Context, el *openui.Element) {
	col := ui.Column(c).FillWidth()
	binding, bound := el.Props["open"].(openui.Binding)
	open := ui.Local(col, "open", func() bool { return openui.Truthy(el.Props["open"]) })
	if bound {
		*open = openui.Truthy(v.app.rt.State(string(binding)))
	}
	col.Children(func() {
		if ui.Collapsible(c, str(el, "title"), open, func() {
			ui.Column(c).FillWidth().Padding(10, 0).Gap(10).Children(func() { v.children(c, el.Props["children"]) })
		}).FillWidth().Changed() && bound {
			v.app.carry(v.app.rt.Write(string(binding), *open))
			c.Invalidate()
		}
	})
}

func (v *view) dialog(c *ui.Context, el *openui.Element) {
	binding, bound := el.Props["open"].(openui.Binding)
	open := openui.Truthy(el.Props["open"])
	if bound {
		open = openui.Truthy(v.app.rt.State(string(binding)))
	}
	was, title := open, str(el, "title")
	native.Dialog(c, &open, 440, title, func() {
		around := v.form
		v.form = nil
		defer func() { v.form = around }()
		ui.Text(c, title).FontSize(16).FontWeight(600)
		v.children(c, el.Props["children"])
	})
	if was && !open && bound {
		v.app.carry(v.app.rt.Write(string(binding), false))
		c.Invalidate()
	}
}

func (v *view) divider(c *ui.Context, _ *openui.Element) {
	ui.Box(c).FillWidth().Height(1).Background(v.pal.Hairline)
}
