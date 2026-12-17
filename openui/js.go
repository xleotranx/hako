package openui

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
)

// The JavaScript rules that the language keeps (§3.1), so that every client
// agrees on every value.

// isSpace reports whether JavaScript's trim and Number skip r.
func isSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return r >= 0x2000 && r <= 0x200A
}

func trim(s string) string { return strings.TrimFunc(s, isSpace) }

// digitsAt returns the end of the digits of s from i.
func digitsAt(s string, i int) int {
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return i
}

// decimalPrefix returns the length of the longest decimal number s starts with, or 0.
func decimalPrefix(s string) int {
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	end := digitsAt(s, i)
	digits := end - i
	if end < len(s) && s[end] == '.' {
		frac := digitsAt(s, end+1)
		if digits+frac-end-1 > 0 {
			digits, end = digits+frac-end-1, frac
		}
	}
	if digits == 0 {
		return 0
	}
	if end < len(s) && (s[end] == 'e' || s[end] == 'E') {
		j := end + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		if e := digitsAt(s, j); e > j {
			end = e
		}
	}
	return end
}

func infinity(s string) (float64, bool) {
	switch s {
	case "Infinity", "+Infinity":
		return math.Inf(1), true
	case "-Infinity":
		return math.Inf(-1), true
	}
	return 0, false
}

// stringToNumber is Number(s): NaN when s is not a number.
func stringToNumber(s string) float64 {
	s = trim(s)
	if s == "" {
		return 0
	}
	if f, ok := infinity(s); ok {
		return f
	}
	if len(s) > 2 && s[0] == '0' {
		base := map[byte]float64{'x': 16, 'X': 16, 'o': 8, 'O': 8, 'b': 2, 'B': 2}[s[1]]
		if base != 0 {
			n := 0.0
			for _, c := range []byte(s[2:]) {
				d := strings.IndexByte("0123456789abcdef", c|0x20)
				if d < 0 || float64(d) >= base {
					return math.NaN()
				}
				n = n*base + float64(d)
			}
			return n
		}
	}
	if decimalPrefix(s) != len(s) {
		return math.NaN()
	}
	f, _ := strconv.ParseFloat(s, 64) // out of range gives an infinity, as in JavaScript
	return f
}

// parseFloat reads the number that s starts with, or NaN.
func parseFloat(s string) float64 {
	s = strings.TrimLeftFunc(s, isSpace)
	for _, w := range []string{"Infinity", "+Infinity", "-Infinity"} {
		if strings.HasPrefix(s, w) {
			f, _ := infinity(w)
			return f
		}
	}
	n := decimalPrefix(s)
	if n == 0 {
		return math.NaN()
	}
	f, _ := strconv.ParseFloat(s[:n], 64)
	return f
}

// numberToString writes x as JavaScript does.
func numberToString(x float64) string {
	switch {
	case math.IsNaN(x):
		return "NaN"
	case math.IsInf(x, 1):
		return "Infinity"
	case math.IsInf(x, -1):
		return "-Infinity"
	case x == 0:
		return "0"
	}
	if a := math.Abs(x); a >= 1e-6 && a < 1e21 {
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	s := strconv.FormatFloat(x, 'e', -1, 64)
	mantissa, exp, _ := strings.Cut(s, "e")
	return mantissa + "e" + exp[:1] + strings.TrimLeft(exp[1:], "0")
}

// toNumber is the language's number of any value: 0 for what has none.
func toNumber(v any) float64 {
	switch v := v.(type) {
	case float64:
		return v
	case string:
		if n := stringToNumber(v); !math.IsNaN(n) {
			return n
		}
	case bool:
		if v {
			return 1
		}
	}
	return 0
}

// toString is String(v), cut at maxString.
func toString(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case float64:
		return numberToString(v)
	}
	var b strings.Builder
	appendString(&b, v, 0)
	return b.String()
}

func appendString(b *strings.Builder, v any, depth int) {
	if b.Len() > maxString || depth > maxLowerDepth {
		return
	}
	switch v := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(v))
	case float64:
		b.WriteString(numberToString(v))
	case string:
		b.WriteString(v)
	case []any:
		for i, item := range v {
			if b.Len() > maxString {
				return
			}
			if i > 0 {
				b.WriteByte(',')
			}
			if item != nil {
				appendString(b, item, depth+1)
			}
		}
	default:
		b.WriteString("[object Object]")
	}
}

// text is toString, with "" for nil.
func text(v any) string {
	if v == nil {
		return ""
	}
	return toString(v)
}

func truthy(v any) bool {
	switch v := v.(type) {
	case nil:
		return false
	case bool:
		return v
	case float64:
		return v != 0 && !math.IsNaN(v)
	case string:
		return v != ""
	}
	return true
}

func isScalar(v any) bool {
	switch v.(type) {
	case bool, float64, string:
		return true
	}
	return false
}

// looseEqual is == of two scalars.
func looseEqual(a, b any) bool {
	if x, ok := a.(string); ok {
		if y, ok := b.(string); ok {
			return x == y
		}
	}
	return looseNumber(a) == looseNumber(b)
}

func looseNumber(v any) float64 {
	if s, ok := v.(string); ok {
		return stringToNumber(s)
	}
	return toNumber(v)
}

// round is Math.round: halves go up.
func round(x float64) float64 {
	if f := math.Floor(x); x-f >= 0.5 {
		return f + 1
	} else if x-f < 0.5 {
		return f
	}
	return x
}

// unitAt returns the UTF-16 unit of s at i, as text.
func unitAt(s string, i int) (string, bool) {
	units := utf16.Encode([]rune(s))
	if i < 0 || i >= len(units) {
		return "", false
	}
	return string(utf16.Decode(units[i : i+1])), true
}

// stringLength is a string's .length.
func stringLength(s string) int {
	n := 0
	for _, r := range s {
		n += max(utf16.RuneLen(r), 1)
	}
	return n
}

// ToText is v as a program shows it: "" for nil.
func ToText(v any) string { return text(v) }

// ToNumber is v as a program computes with it: 0 for what is not a number.
func ToNumber(v any) float64 { return toNumber(v) }

// Truthy reports whether a program takes v for true.
func Truthy(v any) bool { return truthy(v) }
