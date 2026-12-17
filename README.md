# Hako

Describe a small app, and Hako builds it: a real one, drawn with native Mac
components, that keeps what you enter in it.

This repository is a Go library, and a Mac app on top of it.

| Package | What it is |
| --- | --- |
| `builder` | Asks a model for an app or a change, and has it checked and corrected |
| `miniapp` | The components, the prompt, and `App`, which runs a program and draws it |
| `openui` | Reads and runs OpenUI Lang, the language that the model writes |
| `llm` | Streams from any provider with an OpenAI-compatible API |
| `cmd/hako` | The Mac app; its parts are in `internal` |

## Run the app

```sh
# Set OPENCODE_GO_KEY in the ignored .env file for OpenCode Go.
make dev
```

`make dev` rebuilds the app as you edit, also for a change in the library. Without
`.env`, add the key in Settings; it goes to the Keychain. Apps are files in the
app's data folder, one for each.

The existing `OPENCODE_API_KEY` takes precedence if both variables are
set. Hako only uses `OPENCODE_GO_KEY` for the OpenCode Go endpoint.

## Build an app from one prompt

In **New app**, describe the view, data and automation together, then press
**Build app**. For example, try one of these prompts.

> Watch ~/Downloads. Make an Excel report with file names, extensions and
> sizes. Show a bar chart of total bytes per extension and a Rescan button.

> Give me an inbox. Whenever a file arrives, rebuild a searchable Excel
> index of its name, size and last modification time.

> Read "~/Documents/Shop orders.xlsx" every day at 09:30. Group the Amount
> column by Customer and show the largest customers first.

Hako generates the native view and JavaScript, runs the script once to create
the app's workbook, and starts the requested trigger. **Open inbox** opens an
app-owned folder for workflows without an external folder. **Open report**
opens the generated workbook. Simple apps can still use local state alone.

Each workflow can read one folder and one existing Excel file. Use absolute
paths or `~/` and quote paths with spaces. The model can select an input from
your request or an existing binding. It cannot specify a new filesystem path.
macOS may ask for access to protected folders. A connected source workbook
stays read-only. Hako writes to the app's own table.

**Change this app** can change the view, script and trigger together. For
example, ask it to run hourly instead of watching the folder. **Undo change**
restores the previous definition and keeps the current records. The model
receives your prompt, including paths you type, and the current definition
when editing. Script validation uses empty inputs. The builder does not
upload the contents of connected files.

### Use Excel as an editable database

Try this in **New app** with a model connected.

> Build an inventory app with Excel as its database. Use columns sku, name,
> quantity and price. Add, edit and delete by unique SKU. Show total stock
> value, low stock below five and a searchable table. Refresh from Excel.

In **Excel** mode, **Open workbook** opens the app-owned database. Changes
saved in a spreadsheet editor appear in Hako within a few seconds while it
runs. **Reload** checks immediately. The first column is the unique key.
Keep the original sheets, header order and plain values. If a key is
duplicated or headers change, correct the workbook to resume syncing.

The app checks the workbook revision before saving. If it changed on disk,
review the refreshed record before retrying. Finish editing in one place
before switching editors. This is a single-user workbook. Each app save rebuilds
the worksheets from values, so keep formulas and custom formatting in a
separate file. Hako keeps the most recently accepted external workbook in
`Reports/Backups`. Ordinary generated reports still protect the output
against external changes.

### Track sales across sheets

> Build a sales and inventory app with one Excel workbook containing Products,
> Customers and Orders. Show revenue and available stock. Let me add, edit
> and delete orders and adjust stock automatically.

Hako creates three linked sheets. Each order references one product SKU and
one customer ID. Enter opening stock before sales. Hako calculates available
stock from opening stock minus current orders, so changing a product on an
order returns units to the original SKU. Deleting an order restores stock.
The app copies the selling price into each new order and keeps historical
prices when you change the catalog price.

For direct edits in Excel, enter an order ID, SKU, customer ID, whole positive
quantity and unit price. Hako recalculates `stock` and `total` while open.
Fix unknown IDs or oversold quantities in Excel before continuing. Close
and reopen the file to see values written by Hako.

Multi-sheet scripts receive `previous` as an object keyed by sheet name.
Return all sheets together, including unchanged rows. Hako checks the keys
and workbook revision before replacing the file. The view queries each
sheet separately with `Query("report.list", {sheet: "Products"}, {rows: []})`.

## Run a local Excel app

Choose **New Excel report** on the new app screen. Pick a folder or an
`.xlsx` file, press **Preview**, then **Save changes** and **Generate report**.
**Open report** opens the app's workbook. These steps work without a model.
The default script copies the first sheet if it contains data, otherwise it lists
the files. The folder scan reads metadata for visible regular files directly in
the folder. It skips links, subfolders and file contents.

**Excel inventory** is a second starter. Enter a SKU, product and quantity,
then save. Use **Edit** to load a product or enter its SKU again to update it.
To merge existing products, connect a workbook under **Data & automation**,
save the settings and press **Import sheet**. Use headers `sku`, `name` and
`quantity`. A matching SKU updates an existing product. The input file stays
unchanged. Inventory edits live in the app's own workbook.

Each app has one optional workflow. **Data & automation** can add it to an
existing app. **Draft with AI** sends the script description to the configured
model. Review and preview the draft before saving. You can also edit
the JavaScript directly.

### Write a script

The editor takes a synchronous JavaScript function body. Return an array of
flat objects. Field names become Excel headers. This example totals file sizes
by extension.

```js
const groups = new Map()
for (const file of files) {
  const key = file.extension || "Other"
  groups.set(key, (groups.get(key) || 0) + file.size)
}
return Array.from(groups, ([Type, Bytes]) => ({Type, Bytes}))
```

- `files` contains name, size in bytes, extension and modified time in UTC.
- `rows` contains the input workbook's first sheet. The first row must have
  unique headers. Values are text. Convert numeric cells with `Number(value)`.
- `previous` contains the last saved report, also as text. Use it for stateful
  operations such as adding a record.
- `args` holds arguments supplied by the app, or an empty object for the
  editor preview, Run now and automatic runs.

The host exposes `folder.list`, `sheet.list`, `report.list` and `report.preview`
as OpenUI queries. The mutation `report.run` runs the saved function and
replaces the report. Only the native editor binds local paths. Each execution
uses a fresh QuickJS VM with a 32 MiB JS heap limit and a three-second
evaluation deadline. Keep inputs small. Limits include 5,000 directory
entries or data rows, 64 columns and a 2 MiB script output.

### Automation and recovery

**Manual** is the default. **Watch** polls every five seconds and runs on a
new input snapshot. **Every minute** and **Hourly** run at intervals starting
when enabled or when Hako launches. Generated daily schedules use the Mac's
local time. These modes work while Hako is running,
even when viewing another app. Runs for an app never write concurrently.
An automation error pauses the trigger. Fix the problem and select the
trigger again. The editor shows the latest 20 runs.

Reports are in `Reports/<app-id>.xlsx` under Hako's data directory. Each run
rebuilds the workbook. Keep custom formatting and formulas in a separate
copy. If Hako detects an external edit it stops before replacing the report.
Move the edited workbook aside and reconnect it as an input to import the
changes. Deleting a Hako app leaves its workbook on disk.

## Use the library

```go
b := builder.Builder{APIKey: key}
src, err := b.Build(ctx, builder.Job{
	Request: "A habit tracker with streaks",
	Usable:  func(draft string) { /* show it while it is checked */ },
})

app := miniapp.New(host, savedState) // on the UI thread
app.SetProgram(src, false)
app.View(c, nil)    // in a frame
state := app.State() // keep it with src
```

`host` does what an app can't do itself: see `miniapp.Host`.

## Check

`make check` runs the lifetime vet, lint, the tests with the race detector and
without cgo, and the build. To try the prompt on a real model, name a folder for
the programs it writes:

```sh
MINIAPP_MODEL=/tmp/apps MINIAPP_SHOTS=/tmp/apps go test ./miniapp -run TestModel -v -timeout 20m
```

`openui` follows the OpenUI project; see [its licence](openui/LICENSE) and
[the notices](THIRD_PARTY_NOTICES.md).

### Live model tests

With an OpenCode Go key exported, the following opt-in test uses the real
DeepSeek 4.1 Flash model. It creates a temporary folder and generated app,
waits for the five-second timer, verifies the view and workbook after file
changes, and presses Rescan. It logs the generated app's data directory.

```sh
HAKO_LIVE_WATCH="$(mktemp -d)" GOWORK=off go test -count=1 -v -timeout 3m ./internal/plugins/apps -run '^TestLiveWatch$'
```

The inventory test generates an app from one prompt, enters data through
the native controls, changes the workbook with a second Excelize instance,
and checks search, totals, updates, deletion and invalid input.

```sh
HAKO_LIVE_INVENTORY="$(mktemp -d)" GOWORK=off go test -count=1 -v -timeout 3m ./internal/plugins/apps -run '^TestLiveInventory$'
```

The live sales test generates a three-sheet app from one prompt. It exercises
the order controls and verifies stock, sale prices and order totals in the
workbook, including rejected orders and cancelled deletion.

```sh
HAKO_LIVE_SALES="$(mktemp -d)" GOWORK=off go test -count=1 -v -timeout 4m ./internal/plugins/apps -run '^TestLiveSales$'
```
