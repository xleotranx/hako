package openui

import "strings"

// Merge applies patch, the changed statements of an edit, to program (§7). A
// statement of patch replaces the one of its name or is added, "name = null"
// deletes one, and what root no longer reaches goes. State always stays.
func Merge(program, patch string) string {
	program, patch = stripFences(program), stripComments(stripFences(patch))
	added := split(patch)
	if len(added) == 0 {
		return program
	}
	type part struct {
		name, raw string
		expr      node
	}
	var parts []part
	index := map[string]int{} // into parts, by name
	add := func(src string, s statement) {
		p := part{s.name, trim(src[s.start:s.end]), s.expr}
		if i, ok := index[s.name]; ok {
			parts[i] = p
			return
		}
		index[s.name] = len(parts)
		parts = append(parts, p)
	}
	for _, s := range split(program) {
		add(program, s)
	}
	for _, s := range added {
		if s.expr == node(litNode{}) {
			delete(index, s.name)
		} else {
			add(patch, s)
		}
	}

	_, collect := index["root"]
	reached := map[string]bool{"root": true}
	for queue := []string{"root"}; collect && len(queue) > 0; queue = queue[1:] {
		walk(parts[index[queue[0]]].expr, func(n node) {
			ref, ok := n.(refNode)
			if _, known := index[string(ref)]; ok && known && !reached[string(ref)] {
				reached[string(ref)] = true
				queue = append(queue, string(ref))
			}
		})
	}
	var lines []string
	for i, p := range parts {
		if at, ok := index[p.name]; ok && at == i && (!collect || reached[p.name] || p.name[0] == '$') {
			lines = append(lines, p.raw)
		}
	}
	return strings.Join(lines, "\n")
}
