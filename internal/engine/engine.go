package engine

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/xleotranx/hako/miniapp"
)

type Binding struct {
	Sheets                                     map[string][]string
	Columns                                    []string
	Folder, Workbook, Report, Revision, Script string
}

type Result struct {
	Data                  Row
	Revision, Fingerprint string
}

type tool struct {
	name string
	spec miniapp.Tool
	call func(context.Context, Binding, Row) (Result, error)
}

var registry = []tool{
	{"folder.list", miniapp.Tool{Signature: "folder.list({}) → {rows: {name, size, extension, modified}[]}", About: "Connected folder metadata, bytes and UTC timestamps."}, func(ctx context.Context, b Binding, _ Row) (Result, error) {
		rows, err := Folder(ctx, b.Folder)
		return result(rows, err)
	}},
	{"sheet.list", miniapp.Tool{Signature: "sheet.list({}) → {rows: object[]}", About: "First Excel sheet. Headers are keys, values are text."}, func(ctx context.Context, b Binding, _ Row) (Result, error) {
		rows, err := Workbook(ctx, b.Workbook)
		return result(rows, err)
	}},
	{"report.list", miniapp.Tool{Signature: "report.list({sheet?: string}) → {rows: object[]}", About: "Last saved Excel report as text. Pass sheet for a multi-sheet database."}, func(ctx context.Context, b Binding, args Row) (Result, error) {
		if len(b.Sheets) > 0 {
			return b.listSheet(ctx, args)
		}
		rows, _, err := b.readTable(ctx)
		if errors.Is(err, os.ErrNotExist) {
			return result(Rows{}, nil)
		}
		return result(rows, err)
	}},
	{"report.preview", miniapp.Tool{Signature: "report.preview({...}) → {rows: object[]}", About: "Run the saved script on files, rows and previous report rows without writing, passing arguments as args."}, func(ctx context.Context, b Binding, args Row) (Result, error) { return b.run(ctx, args, false, "") }},
	{"report.run", miniapp.Tool{Signature: "report.run({...}) → {rows: object[]}", About: "Run the saved JavaScript and replace the app's own report workbook.", Changes: true}, func(ctx context.Context, b Binding, args Row) (Result, error) { return b.run(ctx, args, true, "") }},
}

func Tools() []miniapp.Tool {
	var tools []miniapp.Tool
	for _, t := range registry {
		tools = append(tools, t.spec)
	}
	return tools
}

func result(rows Rows, err error) (Result, error) {
	if err != nil {
		return Result{}, err
	}
	// OpenUI consumes JSON arrays, not typed Go slices.
	items := make([]any, len(rows))
	for i, row := range rows {
		items[i] = row
	}
	sample := []any{}
	for _, row := range rows[:min(len(rows), 50)] {
		var fields []string
		for _, k := range slices.Sorted(maps.Keys(row)) {
			fields = append(fields, fmt.Sprint(k, "  ", row[k]))
		}
		line := []rune(strings.Join(fields, "    ·    "))
		sample = append(sample, string(line[:min(len(line), 300)]))
	}
	return Result{Data: Row{"rows": items, "sample": sample}}, nil
}

func (b Binding) Call(ctx context.Context, name string, mutation bool, args Row) (Result, error) {
	for _, t := range registry {
		if t.name == name && t.spec.Changes == mutation {
			return t.call(ctx, b, args)
		}
	}
	return Result{}, fmt.Errorf("unavailable operation %q", name)
}

// Watch runs the same transform as report.run, skipping unchanged snapshots.
func (b Binding) Watch(ctx context.Context, previous string) (Result, error) {
	return b.run(ctx, Row{}, true, previous)
}

func (b Binding) run(ctx context.Context, args Row, write bool, previous string) (Result, error) {
	if len(b.Sheets) > 0 {
		return b.runSheets(ctx, args, write)
	}
	// A report must never drive its own watch trigger, including through aliases.
	if sameFile(b.Folder, filepath.Dir(b.Report)) || sameFile(b.Workbook, b.Report) {
		return Result{}, errors.New("choose inputs outside this app’s report output")
	}
	files, err := Folder(ctx, b.Folder)
	if err != nil {
		return Result{}, err
	}
	rows, err := Workbook(ctx, b.Workbook)
	if err != nil {
		return Result{}, err
	}
	if args == nil {
		args = Row{}
	}
	input := Row{"files": files, "rows": rows, "args": args}
	raw, err := encode(input)
	if err != nil {
		return Result{}, err
	}
	fingerprint := fmt.Sprintf("%x", sha256.Sum256(append(raw, b.Script...)))
	if _, statErr := os.Stat(b.Report); previous == fingerprint && statErr == nil {
		return Result{Fingerprint: fingerprint}, nil
	}
	// The prior workbook is available to stateful scripts but is never a watch input.
	prior, headers, err := b.readTable(ctx)
	if errors.Is(err, os.ErrNotExist) && (len(b.Columns) == 0 || b.Revision == "") {
		prior = Rows{}
	} else if err != nil {
		return Result{}, err
	}
	input["previous"] = prior
	table, err := transform(ctx, b.Script, input)
	if err != nil {
		return Result{}, err
	}
	if len(b.Columns) > 0 {
		if err = validateTable(table, b.Columns); err != nil {
			return Result{}, err
		}
	}
	r, err := result(table, nil)
	r.Fingerprint = fingerprint
	if write {
		r.Revision, err = b.writeReport(ctx, table, headers)
	}
	return r, err
}

func sameFile(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}
