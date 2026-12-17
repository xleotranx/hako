package openui

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

type tokenKind int

const (
	tokEOF     tokenKind = iota
	tokNewline           // "\n"
	tokOp                // an operator or punctuation, in text
	tokString            // its decoded text
	tokNumber
	tokIdent // a name starting with a lowercase letter or "_"
	tokType  // a name starting with an uppercase letter
	tokState // $name, with its "$"
	tokAt    // @name, without its "@"
	tokWord  // true, false or null
)

type token struct {
	kind  tokenKind
	text  string
	num   float64
	start int // byte offset in the source
}

func (t token) is(op string) bool { return t.kind == tokOp && t.text == op }

func isWordStart(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isWord(c byte) bool { return isWordStart(c) || c >= '0' && c <= '9' }

func wordEnd(s string, i int) int {
	for i < len(s) && isWord(s[i]) {
		i++
	}
	return i
}

// tokenize returns the tokens of src, the last of them tokEOF. It never fails:
// a character that matches no rule is skipped (§1.3).
func tokenize(src string) []token {
	out := make([]token, 0, len(src)/4+1)
	add := func(kind tokenKind, text string, start int) {
		out = append(out, token{kind: kind, text: text, start: start})
	}
	for i := 0; i < len(src); {
		start, c := i, src[i]
		var next byte
		if i+1 < len(src) {
			next = src[i+1]
		}
		switch {
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case c == '\n':
			add(tokNewline, "\n", start)
			i++
		case c == '#' || c == '/' && next == '/':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case c == '"':
			i = stringEnd(src, i)
			add(tokString, decodeDouble(src[start:i]), start)
		case c == '\'':
			i = stringEnd(src, i)
			add(tokString, decodeSingle(src[start:i]), start)
		case c >= '0' && c <= '9' || c == '-' && next >= '0' && next <= '9' && !afterValue(out):
			i = numberEnd(src, i+1)
			out = append(out, token{kind: tokNumber, num: stringToNumber(src[start:i]), start: start})
		case c == '&' || c == '|':
			if i++; next == c {
				i++
			}
			add(tokOp, string([]byte{c, c}), start) // one means two
		case strings.IndexByte("=!<>", c) >= 0:
			if i++; next == '=' {
				i++
			}
			add(tokOp, src[start:i], start)
		case strings.IndexByte("()[]{},:.?+-*/%", c) >= 0:
			i++
			add(tokOp, src[start:i], start)
		case c == '$' && isWordStart(next):
			i = wordEnd(src, i+1)
			add(tokState, src[start:i], start)
		case c == '@' && isWordStart(next):
			i = wordEnd(src, i+1)
			add(tokAt, src[start+1:i], start)
		case isWordStart(c):
			i = wordEnd(src, i)
			switch w := src[start:i]; {
			case w == "true" || w == "false" || w == "null":
				add(tokWord, w, start)
			case c >= 'A' && c <= 'Z':
				add(tokType, w, start)
			default:
				add(tokIdent, w, start)
			}
		default:
			_, n := utf8.DecodeRuneInString(src[i:])
			i += n
		}
	}
	return append(out, token{kind: tokEOF, start: len(src)})
}

// afterValue reports whether a "-" after the tokens subtracts.
func afterValue(out []token) bool {
	if len(out) == 0 {
		return false
	}
	t := out[len(out)-1]
	switch t.kind {
	case tokString, tokNumber, tokIdent, tokType, tokState, tokAt, tokWord:
		return true
	case tokOp:
		return t.text == ")" || t.text == "]"
	case tokEOF, tokNewline:
	}
	return false
}

func numberEnd(s string, i int) int {
	i = digitsAt(s, i)
	if i+1 < len(s) && s[i] == '.' && digitsAt(s, i+1) > i+1 {
		i = digitsAt(s, i+1)
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		i = digitsAt(s, i)
	}
	return i
}

// stringEnd returns the end of the string literal that opens at i, its quote included.
func stringEnd(s string, i int) int {
	quote := s[i]
	for i++; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case quote:
			return i + 1
		}
	}
	return len(s)
}

// decodeDouble reads a double-quoted string as JSON, or as it is written where
// JSON refuses it, as for a raw newline.
func decodeDouble(raw string) string {
	var s string
	if json.Unmarshal([]byte(raw), &s) == nil {
		return s
	}
	return strings.TrimSuffix(raw[1:], `"`)
}

func decodeSingle(raw string) string {
	var b strings.Builder
	for i := 1; i < len(raw); i++ {
		c := raw[i]
		if c == '\'' {
			break
		}
		if c == '\\' && i+1 < len(raw) {
			i++
			switch c = raw[i]; c {
			case 'n':
				c = '\n'
			case 't':
				c = '\t'
			}
		}
		b.WriteByte(c)
	}
	return b.String()
}
