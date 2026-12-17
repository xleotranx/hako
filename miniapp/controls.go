package miniapp

import (
	"cmp"
	"math"
	"time"

	"github.com/xleotranx/hako/openui"

	"github.com/egoist/mygo/ui"
	"github.com/xleotranx/wada-kit/native"
)

// form is the state of a Form as its inputs are drawn.
type form struct {
	show    *bool // tell what is wrong, as the user tried to submit it
	invalid bool
	submit  bool // Enter in one of its inputs
}

// field draws a label, the control that build makes, and what is wrong with it.
func (v *view) field(c *ui.Context, label, problem string, build func() ui.Element) {
	ui.Field(c, label, func() {
		control := build()
		if problem != "" {
			control.BorderColor(v.pal.Danger)
		}
	}).Error(problem).FillWidth()
}

func (v *view) input(c *ui.Context, el *openui.Element) {
	value := openui.ToText(v.value(el))
	was := value
	rules, _ := el.Props["rules"].(map[string]any)
	wrong := openui.Validate(value, rules)
	focused := ui.Local(c.Root(), "focus "+fieldName(el), func() bool { return false })
	problem := ""
	if v.form != nil {
		v.form.invalid = v.form.invalid || wrong != ""
		if *v.form.show {
			problem = wrong
		}
	} else if value != "" && !*focused {
		problem = wrong
	}
	v.field(c, str(el, "label"), problem, func() ui.Element {
		kind := el.Props["type"]
		options := native.TextBoxOptions{Multiline: kind == "multiline"}
		var box ui.Element
		if kind == "search" {
			box = ui.SearchField(c, &value)
		} else {
			box = native.TextBox(c, &value, options)
		}
		box.FillWidth().Placeholder(str(el, "placeholder"))
		*focused = box.Focused()
		if value != was {
			v.change(c, el, value)
		}
		if box.Submitted() {
			if plan := el.Props["onSubmit"]; plan != nil {
				v.act(c, plan)
			} else if v.form != nil {
				v.form.submit = true
			}
		}
		return box
	})
}

// limits returns the range of a number control.
func limits(el *openui.Element, lo, hi float64) (float64, float64, float64) {
	lo = num(el, "min", lo)
	hi = max(num(el, "max", hi), lo)
	step := num(el, "step", 1)
	if step <= 0 || math.IsNaN(step) {
		step = 1
	}
	return lo, hi, step
}

func (v *view) numberInput(c *ui.Context, el *openui.Element) {
	lo, hi, step := limits(el, -1e12, 1e12)
	n := openui.ToNumber(v.value(el))
	v.field(c, str(el, "label"), "", func() ui.Element {
		box := ui.NumberInput(c, &n, lo, hi, step).FillWidth()
		if box.Changed() {
			v.change(c, el, n)
		}
		return box
	})
}

func (v *view) slider(c *ui.Context, el *openui.Element) {
	lo, hi, step := limits(el, 0, 100)
	n := min(max(openui.ToNumber(v.value(el)), lo), hi)
	v.field(c, str(el, "label"), "", func() ui.Element {
		return ui.Row(c).FillWidth().Height(29).Gap(10).AlignItems(ui.Center).Children(func() { // as high as the other controls
			if ui.Slider(c, &n, lo, hi).Width(0).Grow(1).Changed() {
				n = min(lo+math.Round((n-lo)/step)*step, hi)
				v.change(c, el, n)
			}
			ui.Text(c, grouped(n, 2, false)).TextColor(v.pal.Muted).NoWrap()
		})
	})
}

func (v *view) choose(c *ui.Context, el *openui.Element) {
	var labels []string
	var options []any
	for _, o := range values(el.Props["options"]) {
		label := openui.ToText(o)
		if m, ok := o.(map[string]any); ok {
			o = m["value"]
			label = openui.ToText(cmp.Or(m["label"], o))
		}
		if o != nil && label != "" {
			labels, options = append(labels, label), append(options, o)
		}
	}
	current, chosen := v.value(el), -1
	for i, o := range options {
		if current != nil && openui.ToText(o) == openui.ToText(current) {
			chosen = i
			break
		}
	}
	was := chosen
	v.field(c, str(el, "label"), "", func() ui.Element {
		var box ui.Element
		style := el.Props["style"]
		if style == "segmented" && chosen < 0 {
			style = "menu" // segments can't show that none is chosen, and would choose one
		}
		switch style {
		case "segmented":
			box = ui.Segmented(c, &chosen, labels...).AlignSelf(ui.Start)
		case "radio":
			box = ui.RadioGroup(c, func() {
				for i, label := range labels {
					ui.Radio(c, &chosen, i, label)
				}
			})
		default:
			label := "Choose…"
			if chosen >= 0 {
				label = labels[chosen]
			}
			box = ui.Select(c, &label, labels).FillWidth()
			if box.Changed() {
				for i, l := range labels {
					if l == label {
						chosen = i
					}
				}
			}
		}
		if chosen != was && chosen >= 0 {
			v.change(c, el, options[chosen])
		}
		return box
	})
}

func (v *view) checkbox(c *ui.Context, el *openui.Element) {
	on := openui.Truthy(v.value(el))
	if native.Checkbox(c, &on, str(el, "label")).Changed() {
		v.change(c, el, on)
	}
}

func (v *view) toggle(c *ui.Context, el *openui.Element) {
	on := openui.Truthy(v.value(el))
	was, label := on, str(el, "label")
	ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).Width(0).Grow(1)
		native.Switch(c, &on, label, native.SwitchOptions{HideLabel: true})
	})
	if on != was {
		v.change(c, el, on)
	}
}

func (v *view) dateInput(c *ui.Context, el *openui.Element) {
	date, ok := parseDate(v.value(el))
	v.field(c, str(el, "label"), "", func() ui.Element {
		if !ok {
			b := native.Button(c, "Choose a date", native.ButtonSecondary).FillWidth()
			if b.Clicked() {
				v.change(c, el, today().Format(time.DateOnly))
			}
			return b
		}
		box := ui.DateInput(c, &date).FillWidth()
		if box.Changed() {
			v.change(c, el, date.Format(time.DateOnly))
		}
		return box
	})
}

func (v *view) button(c *ui.Context, el *openui.Element) {
	label, confirm := str(el, "label"), str(el, "confirm")
	style := map[string]native.ButtonVariant{"primary": native.ButtonPrimary, "ghost": native.ButtonGhost}
	variant, ok := style[str(el, "style")]
	if !ok {
		variant = native.ButtonSecondary
	}
	b := native.Button(c, label, variant).AlignSelf(ui.Start).Shrink(0)
	b.Disabled(openui.Truthy(el.Props["disabled"]))
	if el.Props["style"] == "danger" {
		b.TextColor(v.pal.Danger)
	}
	run := func() {
		plan, _ := el.Props["action"].(*openui.Plan)
		v.app.carry(v.app.rt.Act(plan, "", label))
		c.Invalidate()
	}
	if confirm == "" {
		if b.Clicked() {
			run()
		}
		return
	}
	asking := ui.Local(b, "asking", func() bool { return false })
	if b.Clicked() {
		*asking = true
	}
	if ui.AlertDialogWith(c, asking, confirm, "", ui.AlertButton{Label: "Cancel"}, ui.AlertButton{Label: label, Destructive: true}) == 1 {
		run()
	}
}

func (v *view) submitForm(c *ui.Context, f *form, plan any, clicked bool) {
	if !clicked && !f.submit {
		return
	}
	*f.show = f.invalid
	if !f.invalid {
		v.act(c, plan)
	}
	c.Invalidate()
}

func (v *view) formView(c *ui.Context, el *openui.Element) {
	col := ui.Column(c).FillWidth().Gap(12)
	f := &form{show: ui.Local(col, "show", func() bool { return false })}
	around := v.form
	v.form = f
	defer func() { v.form = around }()
	col.Children(func() {
		v.children(c, el.Props["children"])
		b := native.Button(c.Key("submit"), str(el, "submit"), native.ButtonPrimary).AlignSelf(ui.Start)
		v.submitForm(c, f, el.Props["action"], b.Clicked())
	})
}
