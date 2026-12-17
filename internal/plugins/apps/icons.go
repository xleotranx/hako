package apps

import (
	"sync"

	"github.com/egoist/mygo/ui"
)

// icon returns a function that parses the paths of a Lucide icon once.
func icon(paths string) func() *ui.SVG {
	return sync.OnceValue(func() *ui.SVG {
		svg, _ := ui.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">` + paths + `</svg>`))
		return svg
	})
}

var (
	iconPlus  = icon(`<path d="M5 12h14"/><path d="M12 5v14"/>`)
	iconSend  = icon(`<path d="m5 12 7-7 7 7"/><path d="M12 19V5"/>`)
	iconTrash = icon(`<path d="M3 6h18"/><path d="M19 6v14c0 1-1 2-2 2H7c-1 0-2-1-2-2V6"/><path d="M8 6V4c0-1 1-2 2-2h4c1 0 2 1 2 2v2"/>`)
)
