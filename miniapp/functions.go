package miniapp

import (
	"encoding/csv"
	"errors"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/xleotranx/hako/openui"
)

// function is one that a program can call, besides OpenUI's own.
type function struct {
	name, about string
	params      []openui.Param
	call        func(args map[string]any) (any, error)
}

// listArg is a list that may not be there yet.
var listArg = openui.Param{Name: "list", Type: list, Default: []any{}}

// keeps is openui.Func.Keeps for those that return the items they are given.
var keeps = map[string][]int{"Append": {0, 1}, "Update": {0, 2}, "UpdateAll": {0, 1}, "Remove": {0}, "Toggle": {0, 1}, "Search": {0}, "Unique": {0}}

var functions = []function{
	{"Append", "The list with item at its end. An object without an id gets the next one.",
		[]openui.Param{listArg, req("item", anything)}, appendItem},
	{"Update", "The list with changes made to the object of that id.",
		[]openui.Param{listArg, req("id", anything), req("changes", openui.Type{Kind: openui.Object})}, updateItem},
	{"UpdateAll", "The list with changes made to every object, as to clear all ticks.",
		[]openui.Param{listArg, req("changes", openui.Type{Kind: openui.Object})}, func(args map[string]any) (any, error) {
			items := slices.Clone(args["list"].([]any))
			for i, x := range items {
				if m, ok := x.(map[string]any); ok {
					m = maps.Clone(m)
					maps.Copy(m, args["changes"].(map[string]any))
					items[i] = m
				}
			}
			return items, nil
		}},
	{"Remove", "The list without the object of that id, or without that text or number.",
		[]openui.Param{listArg, req("id", anything)}, removeItem},
	{"Has", "Whether a list of texts or numbers has value, or a list of objects has that id.",
		[]openui.Param{listArg, req("value", anything)}, func(args map[string]any) (any, error) {
			return slices.ContainsFunc(values(args["list"]), func(x any) bool { return hasID(x, args["value"]) }), nil
		}},
	{"Toggle", "The list of texts or numbers without value if it has it, and else with it. For ticks, or the dates on which something was done.",
		[]openui.Param{listArg, req("value", anything)}, func(args map[string]any) (any, error) {
			items, value := values(args["list"]), args["value"]
			if without := slices.DeleteFunc(slices.Clone(items), func(x any) bool { return hasID(x, value) }); len(without) < len(items) {
				return without, nil
			}
			return append(slices.Clip(items), value), nil
		}},
	{"Unique", "The list without repeats, and without empty texts. For the groups that the user's data has: @Unique($items.kind).",
		[]openui.Param{listArg}, func(args map[string]any) (any, error) {
			out := []any{}
			for _, x := range values(args["list"]) {
				same := func(o any) bool { return openui.ToText(o) == openui.ToText(x) }
				if openui.ToText(x) != "" && !slices.ContainsFunc(out, same) {
					out = append(out, x)
				}
			}
			return out, nil
		}},
	{"Streak", "How many days in a row a list of dates has, up to today, or to yesterday while today is still open.",
		[]openui.Param{{Name: "dates", Type: list, Default: []any{}}}, streak},
	{"Search", "The items with that text in any of their fields, in capitals or not. All of them when query is empty.",
		[]openui.Param{listArg, req("query", anything)}, searchItems},
	{"Join", "The items of a list as one text, with separator between them.",
		[]openui.Param{listArg, req("separator", text)}, func(args map[string]any) (any, error) {
			var parts []string
			for _, x := range values(args["list"]) {
				parts = append(parts, openui.ToText(x))
			}
			return strings.Join(parts, openui.ToText(args["separator"])), nil
		}},
	{"Csv", "A list of objects as CSV, to copy. fields are the names of those to take, and titles their headings.",
		[]openui.Param{listArg, req("fields", listOf(text)), opt("titles", listOf(text))}, csvText},
	{"Money", "As $1,234.50. currency is a code such as EUR or VND.",
		[]openui.Param{req("value", anything), opt("currency", text)}, func(args map[string]any) (any, error) {
			return money(openui.ToNumber(args["value"]), openui.ToText(args["currency"])), nil
		}},
	{"FormatNumber", "As 1,234.5, with at most that many decimals, 2 by default.",
		[]openui.Param{req("value", anything), {Name: "decimals", Type: number, Default: 2.0}}, func(args map[string]any) (any, error) {
			return grouped(openui.ToNumber(args["value"]), int(min(max(openui.ToNumber(args["decimals"]), 0), 10)), false), nil
		}},
	{"Pow", "base to the power of exponent, as for compound interest.",
		[]openui.Param{req("base", number), req("exponent", number)}, func(args map[string]any) (any, error) {
			return math.Pow(openui.ToNumber(args["base"]), openui.ToNumber(args["exponent"])), nil
		}},
	{"Today", "Today's date, as 2026-01-31.", nil, func(map[string]any) (any, error) { return today().Format(time.DateOnly), nil }},
	{"FormatDate", "A date to read, as Jan 31, 2026, or Saturday, January 31 when long.",
		[]openui.Param{req("date", text), opt("style", oneOf("short", "long"))}, func(args map[string]any) (any, error) {
			return readableDate(args["date"], args["style"] == "long"), nil
		}},
	{"AddDays", "The date that many days later.",
		[]openui.Param{req("date", text), req("days", number)}, func(args map[string]any) (any, error) {
			d, ok := parseDate(args["date"])
			if !ok {
				return nil, errors.New("date must be written as 2026-01-31")
			}
			days := min(max(openui.ToNumber(args["days"]), -1e6), 1e6)
			return d.AddDate(0, 0, int(days)).Format(time.DateOnly), nil
		}},
	{"DaysUntil", "How many days from today to the date, negative once it is past.",
		[]openui.Param{req("date", text)}, func(args map[string]any) (any, error) {
			d, ok := parseDate(args["date"])
			if !ok {
				return nil, nil
			}
			return math.Round(d.Sub(today()).Hours() / 24), nil
		}},
}

func streak(args map[string]any) (any, error) {
	days := map[time.Time]bool{}
	for _, x := range values(args["dates"]) {
		if d, ok := parseDate(x); ok {
			days[d] = true
		}
	}
	day, n := today(), 0.0
	if !days[day] {
		day = day.AddDate(0, 0, -1)
	}
	for ; days[day]; day = day.AddDate(0, 0, -1) {
		n++
	}
	return n, nil
}

func csvText(args map[string]any) (any, error) {
	fields, titles := values(args["fields"]), values(args["titles"])
	var b strings.Builder
	w := csv.NewWriter(&b)
	line := make([]string, len(fields))
	for i, f := range fields {
		line[i] = openui.ToText(f)
		if i < len(titles) {
			line[i] = openui.ToText(titles[i])
		}
	}
	_ = w.Write(line) // into memory, which takes it
	for _, x := range values(args["list"]) {
		row, _ := x.(map[string]any)
		for i, f := range fields {
			line[i] = openui.ToText(row[openui.ToText(f)])
		}
		_ = w.Write(line)
	}
	w.Flush()
	return b.String(), nil
}

func searchItems(args map[string]any) (any, error) {
	query := strings.ToLower(strings.TrimSpace(openui.ToText(args["query"])))
	out := []any{}
	for _, x := range values(args["list"]) {
		fields := []any{x}
		if m, ok := x.(map[string]any); ok {
			fields = fields[:0]
			for name, f := range m {
				if name != "id" {
					fields = append(fields, f)
				}
			}
		}
		if query == "" || slices.ContainsFunc(fields, func(f any) bool {
			return strings.Contains(strings.ToLower(openui.ToText(f)), query)
		}) {
			out = append(out, x)
		}
	}
	return out, nil
}

// today is midnight UTC of the user's date, as parseDate gives.
var today = func() time.Time {
	y, m, d := time.Now().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func parseDate(v any) (time.Time, bool) {
	s, _ := v.(string)
	if len(s) > len(time.DateOnly) {
		s = s[:len(time.DateOnly)] // the date of a time
	}
	d, err := time.Parse(time.DateOnly, s)
	return d, err == nil
}

func readableDate(v any, long bool) string {
	d, ok := parseDate(v)
	switch {
	case !ok:
		return openui.ToText(v)
	case long:
		return d.Format("Monday, January 2")
	}
	return d.Format("Jan 2, 2006")
}

// The arguments are shared with the app's state, so these copy what they change.

func appendItem(args map[string]any) (any, error) {
	items, item := args["list"].([]any), args["item"]
	if m, ok := item.(map[string]any); ok && m["id"] == nil {
		last := 0.0
		for _, x := range items {
			if m, ok := x.(map[string]any); ok {
				last = max(last, openui.ToNumber(m["id"]))
			}
		}
		m = maps.Clone(m)
		m["id"] = last + 1
		item = m
	}
	return append(slices.Clip(items), item), nil
}

// hasID reports whether a list's item is the one that id names.
func hasID(item, id any) bool {
	if m, ok := item.(map[string]any); ok {
		item = m["id"]
	}
	return item != nil && openui.ToText(item) == openui.ToText(id)
}

func updateItem(args map[string]any) (any, error) {
	items := slices.Clone(args["list"].([]any))
	for i, x := range items {
		if m, ok := x.(map[string]any); ok && hasID(x, args["id"]) {
			m = maps.Clone(m)
			maps.Copy(m, args["changes"].(map[string]any))
			items[i] = m
		}
	}
	return items, nil
}

func removeItem(args map[string]any) (any, error) {
	return slices.DeleteFunc(slices.Clone(args["list"].([]any)), func(x any) bool { return hasID(x, args["id"]) }), nil
}

// grouped writes n with commas between thousands, and at most that many
// decimals, or with all of them.
func grouped(n float64, decimals int, all bool) string {
	if p := math.Pow10(decimals); math.Abs(n)*p < 1e15 {
		n = math.Round(float64(n*p)) / p // a half goes up, as people round
	}
	s := strconv.FormatFloat(math.Abs(n), 'f', decimals, 64)
	whole, frac, _ := strings.Cut(s, ".")
	if !all {
		frac = strings.TrimRight(frac, "0")
	}
	for i := len(whole) - 3; i > 0 && !math.IsInf(n, 0); i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	if frac != "" {
		whole += "." + frac
	}
	if n < 0 && strings.Trim(s, "0.") != "" {
		return "-" + whole
	}
	return whole
}

var currencies = map[string]string{
	"": "$", "USD": "$", "EUR": "€", "GBP": "£", "JPY": "¥", "VND": "₫", "INR": "₹", "KRW": "₩",
	"CNY": "CN¥", "AUD": "A$", "CAD": "CA$", "SGD": "S$",
}

func money(n float64, currency string) string {
	currency = strings.ToUpper(currency)
	decimals := 2
	if slices.Contains([]string{"JPY", "VND", "KRW"}, currency) {
		decimals = 0
	}
	s, sign := grouped(math.Abs(n), decimals, true), ""
	if n < 0 && strings.Trim(s, "0.") != "" {
		sign = "-"
	}
	symbol, ok := currencies[currency]
	switch {
	case currency == "VND":
		return sign + s + " " + symbol
	case !ok:
		return sign + currency + " " + s
	}
	return sign + symbol + s
}
