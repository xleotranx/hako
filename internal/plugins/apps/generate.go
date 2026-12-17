package apps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/xleotranx/hako/internal/engine"
	"github.com/xleotranx/hako/internal/store"
	"github.com/xleotranx/hako/miniapp"
	"github.com/xleotranx/hako/openui"
)

const divider = "---workflow---"

const instructions = `

# Complete apps
For simple interactive apps use ordinary OpenUI and $state. For Excel, files, scripts, generated reports or automations, generate the WHOLE working app. The following output format overrides the earlier OpenUI-only rule. Write the OpenUI view first, then a line containing ---workflow--- then ONE JSON line describing the inputs and trigger, then the raw synchronous JavaScript function body. No fences, commentary or closing marker.

Example for a file index:
root = App("File index", [stats, table, Button("Scan now", @Run(scan))])
data = Query("report.list", {}, {rows: []})
scan = Mutation("report.run", {})
stats = Metric("Files", @Count(data.rows))
table = Table([Col("File", data.rows.name), Col("Bytes", data.rows.bytes)], "Drop files into the folder.")
---workflow---
{"folder":"input","workbook":false,"trigger":"Watch"}
return files.map(f => ({name: f.name, bytes: f.size}))

Rules for this format:
- folder is "input" for an explicitly named folder, "inbox" to make an app-owned drop folder, or "none". workbook is true ONLY to read an explicitly named existing .xlsx input. Hako provisions the app's own writable Excel table automatically. Never supply paths or credentials in generated code.
- trigger is "Manual" by default, "Watch" when the user wants input changes, "Every minute", "Hourly" or "Daily HH:MM" (24-hour local time, e.g. "Daily 09:30") for requested timers. Use Watch only with an input. Do not invent schedules.
- The host runs the script once on creation and on each trigger with args = {}. Make that safe and idempotent. Return a flat array of row objects, even for empty data. Each successful run replaces this app's workbook. Its rows are available in the UI through report.list. No imports, async calls, I/O, network, shell commands or external services.
- JavaScript variables: files is an array of {name, size, extension, modified} metadata, rows is the input workbook's first sheet, previous is the last saved table, args is the object passed to report.run or report.preview. Excel values are strings. Use Number for math. For editable data, preserve previous rows and apply explicit actions in args. Use only the user's real initial data.
- Hako shows the live trigger and automatically refreshes queries after a successful write. Do not invent a last scan time or watching status. Match the view's field names and mutation arguments to your script. Use literal tool names from the provided list. Never use @ToAssistant or @OpenUrl in a connected app. For edits preserve existing data and return the updated workflow even if only the script or schedule changed.
`

type spec struct {
	Folder   string `json:"folder"`
	Workbook bool   `json:"workbook"`
	Trigger  string `json:"trigger"`
}

// Only the user's text and existing bindings can supply external paths. A
// generated definition selects capabilities by name, never by filesystem path.
type generation struct {
	base                            string
	current                         *store.Workflow
	folder, workbook, inbox, report string
	next                            *store.Workflow
	dynamic                         bool
}

var inputPath = regexp.MustCompile("(?:^|[[:space:](])(?:\"((?:~/|/)[^\"]+)\"|'((?:~/|/)[^']+)'|\x60((?:~/|/)[^\x60]+)\x60|((?:~/|/)[^[:space:],;]+))")
var homeFolder = regexp.MustCompile(`(?i)\b(?:my |the |watch |scan )?(Downloads|Desktop|Documents) folder\b`)

var requiresWorkflow = regexp.MustCompile(`(?i)\b(excel report|excel workbook|xlsx|run hourly|every minute|watch (?:my |the |a )?(?:inbox|folder|downloads|desktop|documents))\b`)
var namedFolder = regexp.MustCompile(`(?i)\b(?:watch|scan) (?:my |the )?(Downloads|Desktop|Documents)\b`)

func (g *generation) inputs(request string) {
	g.dynamic = requiresWorkflow.MatchString(request)
	home, _ := os.UserHomeDir()
	for _, m := range inputPath.FindAllStringSubmatch(request, -1) {
		path := m[1] + m[2] + m[3]
		if path == "" {
			path = strings.TrimRight(m[4], ".)")
		}
		if strings.HasPrefix(path, "~/") && home != "" {
			path = filepath.Join(home, path[2:])
		}
		if !filepath.IsAbs(path) || filepath.Clean(path) == "/" {
			continue
		}
		if strings.EqualFold(filepath.Ext(path), ".xlsx") {
			g.workbook = path
		} else {
			g.folder = path
		}
	}
	match := homeFolder.FindStringSubmatch(request)
	if match == nil {
		match = namedFolder.FindStringSubmatch(request)
	}
	if match != nil && home != "" && g.folder == "" {
		for _, name := range []string{"Downloads", "Desktop", "Documents"} {
			if strings.EqualFold(name, match[1]) {
				g.folder = filepath.Join(home, name)
			}
		}
	}
}

func (g *generation) prompt() string {
	text := miniapp.Prompt(engine.Tools()...) + "\nToday is " + time.Now().Format(time.DateOnly) + "." + instructions
	text += fmt.Sprintf("\nAvailable external inputs: folder=%t, workbook=%t. Use inbox if a folder is required but unavailable.", g.folder != "", g.workbook != "")
	if w := g.current; w != nil {
		mode := "none"
		if w.Folder != "" {
			mode = "input"
			if w.Folder == g.inbox {
				mode = "inbox"
			}
		}
		trigger := w.Trigger
		if trigger == "" {
			trigger = "Manual"
		}
		meta, _ := json.Marshal(spec{mode, w.Workbook != "", trigger})
		text += "\nExisting workflow to preserve or edit:\n" + divider + "\n" + string(meta) + "\n" + w.Script
	}
	return text
}

func (g *generation) parse(raw string) (*store.Workflow, error) {
	meta, script, ok := strings.Cut(strings.TrimSpace(raw), "\n")
	var s spec
	decoder := json.NewDecoder(strings.NewReader(meta))
	decoder.DisallowUnknownFields()
	if !ok || !json.Valid([]byte(meta)) || decoder.Decode(&s) != nil || strings.TrimSpace(script) == "" {
		return nil, errors.New("expected one JSON line with folder, workbook and trigger, followed by a JavaScript body")
	}
	w := &store.Workflow{Script: strings.TrimSpace(script), Trigger: s.Trigger}
	switch s.Folder {
	case "input":
		if g.folder == "" {
			return nil, errors.New("no external folder provided, use inbox")
		}
		w.Folder = g.folder
	case "inbox":
		w.Folder = g.inbox
	case "none":
	default:
		return nil, errors.New("choose folder input, inbox or none")
	}
	if s.Workbook {
		if g.workbook == "" {
			return nil, errors.New("no existing .xlsx input supplied, use the built-in report table")
		}
		w.Workbook = g.workbook
	}
	switch w.Trigger {
	case "Manual":
		w.Trigger = ""
	case "Watch":
		if w.Folder == "" && w.Workbook == "" {
			return nil, errors.New("the Watch trigger requires an input folder or workbook")
		}
	default:
		if nextRun(w.Trigger, time.Now()) <= 0 {
			return nil, errors.New("unknown trigger, choose Manual, Watch, Hourly, Every minute or Daily HH:MM")
		}
	}
	if g.current != nil {
		w.Revision = g.current.Revision
		w.History = g.current.History
	}
	return w, nil
}

func splitReply(reply string) (string, string, bool) {
	reply = strings.ReplaceAll(reply, "\r\n", "\n")
	view, rest, ok := strings.Cut(reply, "\n"+divider)
	return view, strings.TrimSuffix(strings.TrimSpace(rest), "\x60\x60\x60"), ok
}

var externalAction = regexp.MustCompile(`@(?:ToAssistant|OpenUrl)\s*\(`)
var toolCall = regexp.MustCompile(`\b(Query|Mutation)\s*\(\s*"([^"]+)"`)

func checkView(src string) error {
	problems, ok := miniapp.Check(src)
	if !ok {
		return errors.New("include a complete OpenUI root before the workflow")
	}
	for _, p := range problems {
		if p.Code != "tool-not-found" {
			return errors.New(p.String())
		}
	}
	if externalAction.MatchString(src) {
		return errors.New("remove external actions from the view")
	}
	calls := toolCall.FindAllStringSubmatch(src, -1)
	if len(calls) == 0 {
		return errors.New("connect the view to report.list or another declared tool")
	}
	for _, call := range calls {
		valid := false
		for _, tool := range engine.Tools() {
			if strings.HasPrefix(tool.Signature, call[2]+"(") && tool.Changes == (call[1] == "Mutation") {
				valid = true
				break
			}
		}
		if !valid {
			return fmt.Errorf("unsupported operation %s %s", call[1], call[2])
		}
	}
	return nil
}

func (g *generation) compile(ctx context.Context, reply string) (string, bool, error) {
	view, body, found := splitReply(reply)
	src := openui.Merge(g.base, view)
	if !found {
		if g.dynamic || g.current != nil || g.folder != "" || g.workbook != "" || toolCall.MatchString(src) {
			g.dynamic = true
			return "", true, errors.New("include the complete ---workflow--- section and script")
		}
		return "", false, nil
	}
	g.dynamic = true
	w, err := g.parse(body)
	if err != nil {
		return "", true, err
	}
	if err = checkView(src); err != nil {
		return "", true, err
	}
	// Validate with empty data only. Never include private rows or VM errors
	// produced from local data in a repair request.
	if err = engine.CheckScript(ctx, w.Script); err != nil {
		return "", true, fmt.Errorf("fix the script for empty inputs and args: %w", err)
	}
	g.next = w
	return src, true, nil
}
