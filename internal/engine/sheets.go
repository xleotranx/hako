package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/xuri/excelize/v2"
)

type tables map[string]Rows

// CheckSheets validates the sheet names and key columns before any file I/O.
func CheckSheets(schema map[string][]string) error {
	if len(schema) < 2 || len(schema) > 12 {
		return errors.New("use between 2 and 12 named sheets")
	}
	seen := map[string]bool{}
	for name, fields := range schema {
		lower := strings.ToLower(name)
		if name == "" || strings.Trim(name, " '") != name || strings.ContainsAny(name, "[]:*?/\\\r\n\x00") || len(utf16.Encode([]rune(name))) > 31 || seen[lower] || lower == "history" {
			return fmt.Errorf("invalid or duplicate Excel sheet %q", name)
		}
		seen[lower] = true
		if err := CheckColumns(fields); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

func (b Binding) emptyTables() tables {
	out := tables{}
	for name := range b.Sheets {
		out[name] = Rows{}
	}
	return out
}

// Read all sheets from the same file so a single transaction sees one revision.
func (b Binding) readTables(ctx context.Context) (tables, error) {
	if err := CheckSheets(b.Sheets); err != nil {
		return nil, err
	}
	book, err := openWorkbook(b.Report)
	if errors.Is(err, os.ErrNotExist) && b.Revision == "" {
		return b.emptyTables(), nil
	}
	if err != nil {
		return nil, err
	}
	defer book.Close()
	if len(book.GetSheetList()) != len(b.Sheets) {
		return nil, errors.New("keep all declared worksheets and no extra sheets")
	}
	out := tables{}
	for _, name := range book.GetSheetList() {
		fields, ok := b.Sheets[name]
		if !ok {
			return nil, fmt.Errorf("unexpected worksheet %q", name)
		}
		rows, headers, err := readRows(ctx, book, name, true)
		if err != nil {
			return nil, err
		}
		if !slices.Equal(fields, headers) {
			return nil, fmt.Errorf("%s: expected columns %s", name, strings.Join(fields, ", "))
		}
		if err = validateTable(rows, fields); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out[name] = rows
	}
	if _, err = encode(out); err != nil {
		return nil, err
	}
	return out, nil
}

func (b Binding) listSheet(ctx context.Context, args Row) (Result, error) {
	name, _ := args["sheet"].(string)
	if _, ok := b.Sheets[name]; !ok {
		return Result{}, fmt.Errorf("choose a declared sheet, got %q", name)
	}
	all, err := b.readTables(ctx)
	if err == nil && b.isSales() {
		_, err = reconcileSales(all)
	}
	return result(all[name], err)
}

func (b Binding) transformSheets(ctx context.Context, prior tables, args Row) (tables, error) {
	if args == nil {
		args = Row{}
	}
	raw, err := evaluate(ctx, b.Script, Row{"args": args, "previous": prior, "files": Rows{}, "rows": Rows{}})
	if err != nil {
		return nil, err
	}
	var out tables
	if json.Unmarshal(raw, &out) != nil || len(out) != len(b.Sheets) {
		return nil, errors.New("return an object with an array for every declared sheet")
	}
	for name := range b.Sheets {
		if out[name] == nil {
			return nil, fmt.Errorf("missing array for %s", name)
		}
	}
	if b.isSales() {
		if _, err = reconcileSales(out); err != nil {
			return nil, err
		}
	}
	for name, fields := range b.Sheets {
		if _, err = columns(out[name]); err != nil {
			return nil, err
		}
		if err = validateTable(out[name], fields); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	return out, nil
}

func (b Binding) writeTables(ctx context.Context, data tables) (string, error) {
	if _, err := encode(data); err != nil {
		return "", err
	}
	book := excelize.NewFile()
	defer book.Close()
	names := slices.Sorted(maps.Keys(b.Sheets))
	if b.isSales() {
		names = []string{"Products", "Customers", "Orders"}
	}
	// Rename the initial sheet before creating the rest.
	if err := book.SetSheetName(book.GetSheetName(0), names[0]); err != nil {
		return "", err
	}
	for i, name := range names {
		if i > 0 {
			if _, err := book.NewSheet(name); err != nil {
				return "", err
			}
		}
		if err := writeRows(ctx, book, name, b.Sheets[name], data[name]); err != nil {
			return "", err
		}
		last, _ := excelize.ColumnNumberToName(len(b.Sheets[name]))
		if err := book.SetColWidth(name, "A", last, 18); err != nil {
			return "", err
		}
	}
	return b.commit(ctx, book)
}

func (b Binding) runSheets(ctx context.Context, args Row, write bool) (Result, error) {
	prior, err := b.readTables(ctx)
	if err != nil {
		return Result{}, err
	}
	out, err := b.transformSheets(ctx, prior, args)
	if err != nil {
		return Result{}, err
	}
	summaries := Rows{}
	for _, name := range slices.Sorted(maps.Keys(out)) {
		summaries = append(summaries, Row{"sheet": name, "records": len(out[name])})
	}
	r, err := result(summaries, nil)
	if write {
		r.Revision, err = b.writeTables(ctx, out)
	}
	return r, err
}

// CheckSheetScript exercises the initial state without reading user files.
func (b Binding) CheckSheetScript(ctx context.Context) error {
	if err := CheckSheets(b.Sheets); err != nil {
		return err
	}
	initial, err := b.transformSheets(ctx, b.emptyTables(), nil)
	if err == nil && b.isSales() {
		if len(initial["Products"])+len(initial["Customers"])+len(initial["Orders"]) != 0 {
			return errors.New("return the unchanged workbook when no action is requested")
		}
		return b.checkSalesActions(ctx)
	}
	return err
}
