package apps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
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

Excel database example metadata (use for inventory or editable Excel tables):
{"folder":"none","workbook":false,"trigger":"Excel","columns":["sku","name","quantity","price"]}
- Excel mode automatically reloads external edits to the app's own workbook. Use the user's exact column names with the unique key first. Never use a folder or inbox for this. Use report.list for the UI and report.run for actions. The first header is a nonempty unique key. Return all columns for each row, numeric fields as numbers. Preserve untouched records and return previous unchanged for empty args. Never create sample data.
- Use the form state in save and delete mutations. Inside @Each, assign the selected key to state BEFORE @Run(deleteMutation). Use a separate delete key. Use separate Col cells for Edit and Delete buttons. When text inputs are requested, use Input even for numeric text. Validate every save in JavaScript and throw Error with a short message for invalid input. Never silently return unchanged data for a failed save. Use @Action([@Run(save), @Reset(...)]) so the form only clears on success. Do not show validation errors until submit.
- Count matching rows with @Sum(@Each(data.rows, "r", r.quantity * 1 < 5 ? 1 : 0)). @Count(@Each(...)) counts ALL rows including false entries. Multiply numeric text by 1. Sum row products with @Sum(@Each(data.rows, "r", r.quantity * r.price)).

Rules for this format:
- folder is "input" for an explicitly named folder, "inbox" to make an app-owned drop folder, or "none". workbook is true ONLY to read an explicitly named existing .xlsx input. Hako provisions the app's own writable Excel table automatically. Never supply paths or credentials in generated code.
- trigger is "Manual" by default, "Watch" when the user wants input changes, "Every minute", "Hourly" or "Daily HH:MM" (24-hour local time, e.g. "Daily 09:30") for requested timers. Use Watch only with an input. Do not invent schedules.
- The host runs the script once on creation and on each trigger with args = {}. Make that safe and idempotent. Return a flat array of row objects, even for empty data. Each successful run replaces this app's workbook. Its rows are available in the UI through report.list. No imports, async calls, I/O, network, shell commands or external services.
- JavaScript variables: files is an array of {name, size, extension, modified} metadata, rows is the input workbook's first sheet, previous is the last saved table, args is the object passed to report.run or report.preview. Excel values are strings. Use Number for math. For editable data, preserve previous rows and apply explicit actions in args. Use only the user's real initial data.
- Hako shows the live trigger and automatically refreshes queries after a successful write. Do not invent a last scan time or watching status. Match the view's field names and mutation arguments to your script. Use literal tool names from the provided list. Never use @ToAssistant or @OpenUrl in a connected app. For edits preserve existing data and return the updated workflow even if only the script or schedule changed.
`

type spec struct {
	Sheets   map[string][]string `json:"sheets,omitempty"`
	Columns  []string            `json:"columns,omitempty"`
	Folder   string              `json:"folder"`
	Workbook bool                `json:"workbook"`
	Trigger  string              `json:"trigger"`
}

// Only the user's text and existing bindings can supply external paths. A
// generated definition selects capabilities by name, never by filesystem path.
type generation struct {
	base                            string
	current                         *store.Workflow
	folder, workbook, inbox, report string
	next                            *store.Workflow
	dynamic                         bool
	database                        bool
	multi, sales                    bool
	search                          bool
}

var inputPath = regexp.MustCompile("(?:^|[[:space:](])(?:\"((?:~/|/)[^\"]+)\"|'((?:~/|/)[^']+)'|\x60((?:~/|/)[^\x60]+)\x60|((?:~/|/)[^[:space:],;]+))")
var homeFolder = regexp.MustCompile(`(?i)\b(?:my |the |watch |scan )?(Downloads|Desktop|Documents) folder\b`)

var requiresWorkflow = regexp.MustCompile(`(?i)\b(excel report|excel workbook|xlsx|run hourly|every minute|watch (?:my |the |a )?(?:inbox|folder|downloads|desktop|documents))\b`)
var namedFolder = regexp.MustCompile(`(?i)\b(?:watch|scan) (?:my |the )?(Downloads|Desktop|Documents)\b`)

func (g *generation) inputs(request string) {
	g.dynamic = requiresWorkflow.MatchString(request)
	lower := strings.ToLower(request)
	g.database = strings.Contains(lower, "excel") && (strings.Contains(lower, "database") || strings.Contains(lower, "inventory")) && !strings.Contains(lower, ".xlsx")
	g.sales = strings.Contains(lower, "excel") && !strings.Contains(lower, ".xlsx") && strings.Contains(lower, "order") && strings.Contains(lower, "product") && strings.Contains(lower, "customer") && (strings.Contains(lower, "stock") || strings.Contains(lower, "inventory"))
	g.multi = g.sales || strings.Contains(lower, "multiple sheets") || strings.Contains(lower, "multiple excel sheets") || strings.Contains(lower, "multiple worksheets")
	g.database = g.database || g.multi
	g.search = strings.Contains(lower, "search") && !strings.Contains(lower, "remove search")
	if g.database {
		g.dynamic = true
	}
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
	if g.database && !g.multi {
		text += "\nThis request requires trigger Excel and columns with a unique key first."
	}
	if g.search && !g.multi && (g.database || g.current != nil && len(g.current.Columns) > 0) {
		text += "\nSearch requested. Include Input(\"Search\", $query, \"Search records\", \"search\") above the table. Use shown = @Search(data.rows, $query) for all table columns and actions. Keep summary metrics based on unfiltered data."
	}
	if g.multi || (g.current != nil && len(g.current.Sheets) > 0) {
		text += `
MULTIPLE WORKSHEETS: override all single-table instructions. Use trigger Excel, no columns field, and sheets mapping each exact sheet name to its ordered headers, unique key first. Query each sheet separately: products = Query("report.list", {sheet: "Products"}, {rows: []}). JavaScript receives previous as an OBJECT keyed by sheet name. Each value is an array of rows. Return the entire OBJECT on every action including no action. Use Mutation("report.run", {action: "saveProduct", ...}) etc. Modify only the intended records. Use tabs. Use dedicated form variables for each tab, label text inputs exactly as requested. Edit loads form via @Set. Use Button's confirm for deletion and a dedicated delete ID state set immediately before @Run. Only reset form after success. Never put inline JS in the view.
`
		if g.sales || (g.current != nil && reflect.DeepEqual(g.current.Sheets, engine.SalesSheets())) {
			meta, _ := json.Marshal(spec{Folder: "none", Trigger: "Excel", Sheets: engine.SalesSheets()})
			text += "Use exactly this metadata line:\n" + string(meta) + `
Use these exact action names and arguments for BOTH UI mutations and JS: saveProduct {sku,name,opening,price}, saveCustomer {id,name,email}, saveOrder {id,sku,customerId,quantity}, deleteProduct {sku}, deleteCustomer {id}, deleteOrder {id}. The action name is args.action. Each Save adds when the key is absent and replaces the matching row when it exists. IDs cannot be renamed. No originalId, originalSku or edit flags. Edit buttons only populate fields. For example, save = Mutation("report.run", {action:"saveOrder",id:$orderId,sku:$orderSku,customerId:$buyer,quantity:$quantity}). The submit action must start with @Run(save). Put paired table buttons in separate Cols. Do not implement separate stock calculations or stock checks in JavaScript.
Hako automatically computes Products.stock = opening minus all current order quantities per SKU, and Orders.total = quantity times unitPrice. Include stock and total as placeholders on new rows. Do not adjust opening on order changes. Hako rejects overselling, invalid references and deleting referenced records. JS implements CRUD by key, preserves all other rows, validates inputs, and copies product price to order unitPrice on creation or SKU switch. Keep the original unitPrice for same-SKU edits. Quantities are whole numbers. Keep keys as text. No-action returns previous. Do not add fabricated data. Use simple text fields, not numeric steppers. Use literal tool names, no unsupported functions.
`
		}
	}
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
		meta, _ := json.Marshal(spec{Sheets: w.Sheets, Columns: w.Columns, Folder: mode, Workbook: w.Workbook != "", Trigger: trigger})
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
	if g.multi && len(s.Sheets) == 0 {
		return nil, errors.New("use sheets metadata for a multi-sheet Excel database")
	}
	if g.sales && !reflect.DeepEqual(s.Sheets, engine.SalesSheets()) {
		return nil, errors.New("use the exact Products, Customers and Orders schema provided")
	}
	if len(s.Sheets) > 0 && (w.Trigger != "Excel" || len(s.Columns) > 0) {
		return nil, errors.New("use Excel with sheets instead of columns")
	}
	if g.current != nil && len(g.current.Sheets) > 0 && !reflect.DeepEqual(g.current.Sheets, s.Sheets) {
		return nil, errors.New("preserve the existing sheet names and columns")
	}
	if g.database && w.Trigger != "Excel" {
		return nil, errors.New("use trigger Excel with columns and no folder for the editable workbook")
	}
	if len(s.Columns) > 0 && w.Trigger != "Excel" {
		return nil, errors.New("columns require the Excel trigger")
	}
	if g.current != nil && len(g.current.Columns) > 0 && !slices.Equal(s.Columns, g.current.Columns) {
		return nil, errors.New("keep the existing Excel workbook columns in order")
	}
	switch w.Trigger {
	case "Excel":
		if w.Folder != "" || w.Workbook != "" {
			return nil, errors.New("the Excel trigger uses the app workbook, with folder none and workbook false")
		}
		if len(s.Sheets) > 0 {
			if err := engine.CheckSheets(s.Sheets); err != nil {
				return nil, err
			}
			w.Sheets = s.Sheets
			break
		}
		if err := engine.CheckColumns(s.Columns); err != nil {
			return nil, err
		}
		w.Columns = s.Columns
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
	if w.Trigger == "Excel" && g.search && !strings.Contains(src, "@Search(") {
		return "", true, errors.New("missing requested search field: use @Search(data.rows, $query) for the table")
	}
	if w.Trigger == "Excel" && strings.Contains(src, "@Count(@Each(") {
		return "", true, errors.New("count matches using @Sum(@Each(..., condition ? 1 : 0))")
	}
	if reflect.DeepEqual(w.Sheets, engine.SalesSheets()) {
		if strings.Contains(src, "originalId") || strings.Contains(src, "originalSku") {
			return "", true, errors.New("save by unique key without originalId or originalSku; new keys insert and existing keys update")
		}
	}
	if err = checkView(src); err != nil {
		return "", true, err
	}
	// Validate with empty or synthetic data only. Never include private rows or VM errors
	// produced from local data in a repair request.
	if len(w.Sheets) > 0 {
		for name := range w.Sheets {
			if !strings.Contains(src, "\""+name+"\"") {
				return "", true, fmt.Errorf("include a report.list query for sheet %s", name)
			}
		}
		err = (engine.Binding{Sheets: w.Sheets, Script: w.Script}).CheckSheetScript(ctx)
	} else {
		err = engine.CheckScript(ctx, w.Script, w.Columns)
	}
	if err != nil {
		return "", true, fmt.Errorf("fix the script for empty inputs and args: %w", err)
	}
	g.next = w
	return src, true, nil
}
