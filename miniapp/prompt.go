package miniapp

import (
	"embed"
	"strings"

	"github.com/xleotranx/hako/openui"
)

// Tool is something of the host's that an app can read or change.
type Tool struct {
	// Signature is its name and arguments: notes.list({query?: string}) → {rows: {id, title}[]}
	Signature string
	About     string
	Changes   bool // it changes something, so a Mutation runs it
}

//go:embed examples/*.oui
var examples embed.FS

const language = `You build small desktop apps by writing OpenUI Lang. Hako draws what you write with native Mac controls, as you write it.

# Language
Write one statement on each line: name = expression. Start with root = App(...), then what it refers to, so that the page shows early. A name is one word, as addForm. Every name that you use needs a statement. Arguments go by position, in the order of the signatures; use null to skip one. Optional ones end in "?".
Reply with the program only: no prose, no code fence, no HTML, no JavaScript.

- Values: "text", 12.5, true, null, [a, b], {key: value}.
- State: $name = default declares what the user can change. Pass $name to a $binding<…> argument, and the control reads and sets it. Use it anywhere, and the page follows.
- Operators: + - * / %, == != > < >= <=, && || !, condition ? a : b. "a" + 1 joins text.
- rows.field on a list gives that field of every item. rows.length counts them.
- Functions start with @: @Count(list), @Sum(numbers), @Avg, @Min, @Max, @First(list), @Last, @Round(number, decimals), @Abs, @Floor, @Ceil, @Filter(list, "field", "==", value) with == != > < >= <= or contains, @Sort(list, "field", "desc").
- @Each(list, "item", template) makes one component for each item. Write the template inside it: item is not known in other statements.
- There are no functions besides these and Hako's, below. You can't define one, and there are no loops or lambdas besides @Each.

# Actions
An action argument takes @Action([step, step]), or one step: @Set($name, value), @Reset($name, $other) back to the defaults, @ToAssistant("message") to ask the assistant, who answers by changing the app, @OpenUrl("https://…"), @Copy(text).
Steps run in order, and each sees what those before it set.

# The app's own data
Keep lists in state. Hako saves state, so it is still there when the app opens again.
$tasks = [{id: 1, title: "Buy milk", done: false}]
@Set($tasks, @Append($tasks, {title: $title, done: false}))
@Set($tasks, @Update($tasks, task.id, {done: !task.done}))
@Set($tasks, @Remove($tasks, task.id))
`

const toolsText = `
# Tools
data = Query("tool.name", {argument: value}, {rows: []}) reads, and reads again when an argument changes. The last argument is what data is until the answer comes.
change = Mutation("tool.name", {argument: value}) changes something, when an action runs it: @Action([@Run(change), @Run(data), @Reset($title)]). change.status is "idle", "loading", "success" or "error", and change.error says why.
Use only these tools:
`

const rules = `
# Rules
- Make the app work: every button does something, and every input is used.
- Filter a list that the user searches with @Search, not contains, which minds capitals.
- A Form has its own submit button: put no other in it.
- Bind every input to a $name that something reads.
- What is true for one day only, such as done today, is never a field, as it would still be true tomorrow. Keep the dates, as days: [], and work it out: @Has(h.days, @Today()).
- A $name is one value for the whole page. In a row of @Each, show the row's own fields, and change them with buttons or onChange, not with a $name that all rows would share. In onChange, $value is what the user just chose: NumberInput("Quantity", item.qty, 0, 99, 1, @Set($items, @Update($items, item.id, {qty: $value}))).
- Add and edit with one Form in a Dialog, which a $name opens and closes, as in the Plants example.
- Things in groups are one list, with the group as a field: filter it for each group.
- Show Empty when a list has nothing in it.
- Ask with confirm before deleting what the user would miss.
- Keep it to one purpose. Short labels, in the user's language. No emoji.
- Never invent data that the user would take for real. A list that they will fill in starts empty.
- A $name holds what the user enters or picks. What follows from it, as totals and filtered lists, is a statement without $, which always follows.
- A filter with a choice for all leaves @Filter out for it: shown = $show == "All" ? $items : @Filter($items, "kind", "==", $show).
- @Count and @Filter are for lists. A text is empty when text == "".
- The user may send notes or data instead of a request: then make the app that serves them best. Its lists start with all of that data.
`

// EditRequest asks the model to change its program as instruction says.
func EditRequest(instruction string) string {
	return instruction + `

Change the app in this way. ` + patchRule + `
A $name may hold what the user entered since: keep its name and the shape of its items. A new default for it has no effect.`
}

// FixRequest asks the model to correct problems in its program.
func FixRequest(problems []openui.Problem) string {
	var b strings.Builder
	b.WriteString("Hako found these problems:\n")
	for _, p := range problems[:min(len(problems), 20)] {
		b.WriteString("- " + p.String() + "\n")
	}
	return b.String() + patchRule
}

const patchRule = "Reply with only the statements that change or are new, each whole. name = null removes one."

// review has the model find what Check can't: an app that runs and doesn't do
// what it should. Writing its notes is the thinking that a quick answer skips.
const review = `Now test this app in your head, as the user who asked for it. Write at most 12 short lines, each starting with //:
- For each thing that the request asks for: which control does it, what that sets, and where the page then shows it.
- For each list: what it shows at first, with every choice of each filter, and after something is added. Each field that is read must be one that the items have.
- For each total, chart and table: that it is worked out from the user's data. None may hold made-up numbers.
Then correct every fault you found. `

// Finish returns the program that reply makes of base, and whether there is an
// app to draw. ask sends the model request, about its program src.
//
// A model that answers without thinking is quick, and careless. So it reviews
// its program once, and gets two chances to correct what Hako finds, and only
// if that fails one to think. One that always thinks gets the two chances.
func Finish(base, reply string, quick bool, ask func(src, request string, think bool) (string, error)) (string, bool) {
	src := openui.Merge(base, reply)
	if src == "" {
		return "", false
	}
	problems, ok := Check(src)
	const rounds = 4
	for round := range rounds {
		reviews, thinks := round == 0, round == rounds-1
		if (reviews || thinks) && !quick {
			continue
		}
		if len(problems) == 0 && !reviews {
			break
		}
		request := FixRequest(problems)
		if len(problems) == 0 {
			request = patchRule
		}
		if reviews {
			request = review + request
		}
		patch, err := ask(src, request, thinks)
		if err != nil {
			break
		}
		next := openui.Merge(src, patch)
		left, works := Check(next)
		// A review may mend more than it breaks, and the rounds after it are for that.
		if works && (!ok || reviews || len(left) < len(problems)) {
			src, problems, ok = next, left, true
		}
	}
	return src, ok
}

// Prompt is the system prompt for writing an app, which may use tools.
func Prompt(tools ...Tool) string {
	var b strings.Builder
	b.WriteString(language)
	if len(tools) > 0 {
		b.WriteString(toolsText)
		for _, t := range tools {
			kind := "Query"
			if t.Changes {
				kind = "Mutation"
			}
			b.WriteString("- " + kind + ": " + t.Signature + " — " + t.About + "\n")
		}
	}
	line := func(signature, about string) {
		b.WriteString("- " + signature)
		if about != "" {
			b.WriteString(" — " + about)
		}
		b.WriteString("\n")
	}
	b.WriteString("\n# Components\n")
	for _, g := range groups {
		b.WriteString("\n" + g.title + "\n")
		for _, k := range g.of {
			line(openui.Signature(k.name, k.params), k.about)
		}
	}
	b.WriteString("\n# Hako's functions\n")
	for _, f := range functions {
		line("@"+openui.Signature(f.name, f.params), f.about)
	}
	b.WriteString(rules)
	for _, name := range []string{"tasks", "spending", "plants"} {
		src, err := examples.ReadFile("examples/" + name + ".oui")
		if err != nil {
			panic(err) // it is embedded
		}
		b.WriteString("\n# Example\n" + string(src))
	}
	return b.String()
}
