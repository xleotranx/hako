package openui

import (
	"regexp"
	"slices"
	"strings"
)

var (
	// A line that starts with three backticks: a tag, then the rest.
	reFence           = regexp.MustCompile("^[ \t]*```[ \t]*([A-Za-z0-9_.+-]*)[ \t]*(.*?)[ \t]*\r?$")
	reStatement       = regexp.MustCompile(`^\s*\$?[A-Za-z_][A-Za-z0-9_]*\s*=`)
	reLeadingComments = regexp.MustCompile(`^(\s*(//|#)[^\n]*\n)+`)
)

// startsStatement reports whether s starts with "name =".
func startsStatement(s string) bool {
	m := reStatement.FindString(s)
	return m != "" && !strings.HasPrefix(s[len(m):], "=")
}

// prepare returns the program in src: out of its Markdown fences, without
// comments and the space around it (§1.2).
func prepare(src string) string {
	return trim(stripComments(stripFences(trim(src))))
}

// stripFences returns the program out of the Markdown code fences of src, or
// src when none holds one.
func stripFences(src string) string {
	if !strings.Contains(src, "```") {
		return src
	}
	var (
		blocks  []string // the code of each fence
		outside []string // the lines around them
		body    []string // the code of the open fence
		open    bool
		script  bool // the open fence holds a script, not the program
		quoted  bool // in a string, where a fence is text
		depth   int  // open brackets, through which a string may follow
	)
	scan := func(line string) {
		for i := 0; i < len(line); i++ {
			switch c := line[i]; {
			case quoted && c == '\\':
				i++
			case c == '"':
				quoted = !quoted
			case quoted:
			case strings.IndexByte("([{", c) >= 0:
				depth++
			case strings.IndexByte(")]}", c) >= 0 && depth > 0:
				depth--
			}
		}
	}
	for line := range strings.SplitSeq(src, "\n") {
		var fence []string
		if !quoted {
			fence = reFence.FindStringSubmatch(line)
		}
		if fence == nil {
			if script {
				continue
			}
			if open {
				body = append(body, line)
			} else {
				outside = append(outside, line)
			}
			if quoted || depth > 0 || open || startsStatement(line) {
				scan(line)
			}
			continue
		}
		depth = 0
		tag, rest := fence[1], fence[2]
		if open {
			if !script {
				blocks = append(blocks, strings.Join(body, "\n"))
			}
			open, script, body = false, false, nil
			continue
		}
		if strings.Contains(rest, "```") {
			continue // inline code
		}
		open, script = true, strings.EqualFold(tag, "openui-js")
		switch {
		case startsStatement(rest):
			body = []string{rest}
		case tag != "" && strings.HasPrefix(rest, "=") && !strings.HasPrefix(rest, "=="):
			body = []string{tag + " " + rest}
		}
	}
	if open && !script {
		blocks = append(blocks, strings.Join(body, "\n"))
	}
	fenced, around := strings.Join(blocks, "\n"), strings.Join(outside, "\n")
	if slices.ContainsFunc(blocks, func(b string) bool {
		return startsStatement(reLeadingComments.ReplaceAllString(b, ""))
	}) {
		return fenced
	}
	if slices.ContainsFunc(outside, startsStatement) || trim(fenced) == "" {
		return around
	}
	return fenced
}

// stripComments removes the comments of src, which strings have none of.
func stripComments(src string) string {
	var b strings.Builder
	var quote byte
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case quote != 0:
			if c == '\\' && i+1 < len(src) {
				b.WriteByte(c)
				i++
				c = src[i]
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '#' || c == '/' && i+1 < len(src) && src[i+1] == '/':
			n := strings.IndexByte(src[i:], '\n')
			if n < 0 {
				return b.String()
			}
			i += n
			c = '\n'
		}
		b.WriteByte(c)
	}
	return b.String()
}

// autoClose closes the string and the brackets that src leaves open, and
// reports whether there were any (§4, rule 2).
func autoClose(src string) (string, bool) {
	var stack []byte // the closers due
	var quote byte
	escaped := false
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case escaped:
			escaped = false
		case quote != 0 && c == '\\':
			escaped = true
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '(':
			stack = append(stack, ')')
		case c == '[':
			stack = append(stack, ']')
		case c == '{':
			stack = append(stack, '}')
		case len(stack) > 0 && c == stack[len(stack)-1]:
			stack = stack[:len(stack)-1]
		}
	}
	if quote == 0 && len(stack) == 0 {
		return src, false
	}
	tail := make([]byte, 0, len(stack)+2)
	if quote != 0 {
		if escaped {
			tail = append(tail, '\\')
		}
		tail = append(tail, quote)
	}
	slices.Reverse(stack)
	return src + string(append(tail, stack...)), true
}
