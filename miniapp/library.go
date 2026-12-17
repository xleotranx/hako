package miniapp

import (
	"github.com/xleotranx/hako/openui"

	"github.com/egoist/mygo/ui"
)

// component is one that a program can use. about tells the model when to, and
// what its props mean where their names don't.
type component struct {
	name   string
	about  string
	params []openui.Param
	draw   func(v *view, c *ui.Context, el *openui.Element)
}

const copyAction = "Copy"

var (
	text      = openui.Type{Kind: openui.String}
	number    = openui.Type{Kind: openui.Number}
	boolean   = openui.Type{Kind: openui.Bool}
	list      = openui.Type{Kind: openui.List}
	anything  = openui.Type{Kind: openui.Any}
	action    = openui.Type{Kind: openui.Action}
	children  = listOf(openui.Type{Kind: openui.Component})
	tones     = oneOf("neutral", "accent", "success", "warning", "danger")
	ruleProps = []openui.Param{
		opt("required", boolean), opt("email", boolean), opt("url", boolean), opt("min", number), opt("max", number),
		opt("minLength", number), opt("maxLength", number), opt("pattern", text),
	}
)

func listOf(t openui.Type) openui.Type { return openui.Type{Kind: openui.List, Elem: &t} }

func only(component string) openui.Type {
	return openui.Type{Kind: openui.Component, Of: []string{component}}
}

func oneOf(values ...any) openui.Type { return openui.Type{Kind: openui.String, Enum: values} }

func req(name string, t openui.Type) openui.Param {
	return openui.Param{Name: name, Type: t, Required: true}
}

func opt(name string, t openui.Type) openui.Param { return openui.Param{Name: name, Type: t} }

// alone is a binding that shows something by itself.
func alone(name string, t openui.Type) openui.Param {
	return openui.Param{Name: name, Type: t, Bindable: true, Alone: true}
}

func bind(name string, t openui.Type) openui.Param {
	return openui.Param{Name: name, Type: t, Bindable: true}
}

// groups are the components, in the order that the model is told of them.
// They are set in init, as they refer to functions that draw them all.
var groups []group

type group struct {
	title string
	of    []component
}

var (
	library    = &openui.Library{Root: "App"}
	components = map[string]*component{}
)

func init() {
	groups = []group{
		{"Layout", []component{
			{"App", "The page. Always the root.", []openui.Param{req("title", text), req("children", children), opt("subtitle", text)}, (*view).root},
			{"Column", "Stacks children.", []openui.Param{req("children", children)}, (*view).column},
			{"Row", "Puts children side by side, sharing the width. justify packs them instead.",
				[]openui.Param{req("children", children), opt("justify", oneOf("start", "center", "end", "between"))}, (*view).row},
			{"Grid", "Equal cells, for metrics or cards. Fewer columns when there is no room.",
				[]openui.Param{req("children", children), opt("columns", number)}, (*view).grid},
			{"Card", "A titled box around things that belong together.", []openui.Param{req("children", children), opt("title", text), opt("subtitle", text)}, (*view).card},
			{"Tabs", "Shows one tab at a time. value is the label of the open one.",
				[]openui.Param{req("tabs", listOf(only("Tab"))), alone("value", text)}, (*view).tabs},
			{"Tab", "Only in Tabs.", []openui.Param{req("label", text), req("children", children)}, nil},
			{"Section", "A part that the user folds open.", []openui.Param{req("title", text), req("children", children), alone("open", boolean)}, (*view).section},
			{"Dialog", "A window over the page while open is true. Open it with @Set($open, true).",
				[]openui.Param{req("title", text), req("children", children), {Name: "open", Type: boolean, Required: true, Bindable: true, Alone: true}}, (*view).dialog},
			{"Divider", "A line.", nil, (*view).divider},
		}},
		{"Content", []component{
			{"Text", "", []openui.Param{req("text", anything), opt("style", oneOf("body", "title", "heading", "strong", "muted", "caption")), opt("tone", oneOf(append([]any{"muted"}, tones.Enum...)...))}, (*view).text},
			{"Markdown", "Longer writing: paragraphs, lists, code.", []openui.Param{req("text", text)}, (*view).markdown},
			{"Badge", "A short status or category.", []openui.Param{req("text", anything), opt("tone", tones)}, (*view).badge},
			{"Callout", "A message that stands out.", []openui.Param{req("text", text), opt("tone", tones), opt("title", text)}, (*view).callout},
			{"Metric", "One headline number. note is small text under it, such as a change.",
				[]openui.Param{req("label", text), req("value", anything), opt("note", text), opt("tone", tones)}, (*view).metric},
			{"Progress", "A bar from 0 to max, which is 100 by default.", []openui.Param{req("value", number), opt("max", number), opt("label", text)}, (*view).progress},
			{"Empty", "What to show in place of an empty list.", []openui.Param{req("title", text), opt("message", text)}, (*view).empty},
			{"Link", "", []openui.Param{req("label", text), req("url", text)}, (*view).link},
		}},
		{"Data", []component{
			{"Table", "One Col for each column. The user can sort it.", []openui.Param{req("columns", listOf(only("Col"))), opt("empty", text)}, (*view).table},
			{"Col", "Only in Table. values has one item for each row: text, numbers, or components from @Each.",
				[]openui.Param{req("label", text), req("values", list), opt("format", oneOf("text", "number", "money", "percent", "date")), opt("currency", text)}, nil},
			{"List", "Rows of things.", []openui.Param{req("items", listOf(only("Item"))), opt("empty", text)}, (*view).list},
			{"Item", "Only in List. trailing goes at its end: badges, text, buttons.",
				[]openui.Param{req("title", anything), opt("subtitle", anything), opt("trailing", children), opt("onClick", action)}, (*view).item},
			{"BarChart", "Compares amounts. values is numbers, one for each label, or Series for several sets.",
				[]openui.Param{req("labels", list), req("values", list), opt("title", text), opt("stacked", boolean)}, (*view).barChart},
			{"LineChart", "A change over time. values is as for BarChart.",
				[]openui.Param{req("labels", list), req("values", list), opt("title", text), opt("area", boolean)}, (*view).lineChart},
			{"PieChart", "Parts of a whole, six or fewer.", []openui.Param{req("labels", list), req("values", list), opt("title", text)}, (*view).pieChart},
			{"Series", "Only in the values of a chart.", []openui.Param{req("name", text), req("values", list)}, nil},
		}},
		{"Input", []component{
			{"Input", "Text. type multiline is for long text. onSubmit runs on Enter.",
				[]openui.Param{req("label", text), bind("value", text), opt("placeholder", text), opt("type", oneOf("text", "multiline", "search")), opt("rules", openui.Type{Kind: openui.Object, Fields: ruleProps}), opt("onSubmit", action), opt("onChange", action)}, (*view).input},
			{"NumberInput", "", []openui.Param{req("label", text), bind("value", number), opt("min", number), opt("max", number), opt("step", number), opt("onChange", action)}, (*view).numberInput},
			{"Select", "One of some options: text, or {label, value} objects. Use segmented for two to four short ones that filter or switch a view.",
				[]openui.Param{req("label", text), req("options", list), bind("value", anything), opt("style", oneOf("menu", "segmented", "radio")), opt("onChange", action)}, (*view).choose},
			{"Checkbox", "With a $variable, it sets it. In a row of data, give the row's value, and change the data in onChange.",
				[]openui.Param{req("label", text), bind("value", boolean), opt("onChange", action)}, (*view).checkbox},
			{"Switch", "As Checkbox, for a setting that is on or off.", []openui.Param{req("label", text), bind("value", boolean), opt("onChange", action)}, (*view).toggle},
			{"Slider", "", []openui.Param{req("label", text), bind("value", number), opt("min", number), opt("max", number), opt("step", number), opt("onChange", action)}, (*view).slider},
			{"DateInput", "A date, as \"2026-01-31\".", []openui.Param{req("label", text), bind("value", text), opt("onChange", action)}, (*view).dateInput},
			{"Button", "confirm asks that question first: use it before deleting. Without an action, the label is sent to the assistant.",
				[]openui.Param{req("label", text), opt("action", action), opt("style", oneOf("primary", "secondary", "ghost", "danger")), opt("confirm", text), opt("disabled", boolean)}, (*view).button},
			{"Form", "Inputs with a submit button, which runs action once their rules hold.",
				[]openui.Param{req("children", children), req("submit", text), req("action", action)}, (*view).formView},
		}},
	}
	library.Components = map[string][]openui.Param{}
	for _, g := range groups {
		for i := range g.of {
			k := &g.of[i]
			components[k.name] = k
			library.Components[k.name] = k.params
		}
	}
	library.Functions = map[string]openui.Func{}
	for _, f := range functions {
		library.Functions[f.name] = openui.Func{Params: f.params, Call: f.call, Keeps: keeps[f.name]}
	}
	library.Actions = map[string][]openui.Param{copyAction: {req("text", anything)}}
	if err := library.Check(); err != nil {
		panic(err)
	}
}
