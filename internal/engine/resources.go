// Package engine executes app tools against explicitly bound local resources.
package engine

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

const (
	maxRows    = 5000
	maxColumns = 64
	maxBytes   = 2 << 20
)

type Row = map[string]any
type Rows = []map[string]any

// Folder is a flat snapshot. Never follow links or read file contents.
func Folder(ctx context.Context, path string) (Rows, error) {
	out := Rows{}
	if path == "" {
		return out, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	entries, err := f.ReadDir(maxRows + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(entries) > maxRows {
		return nil, errors.New("choose a folder with at most 5000 entries")
	}
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if strings.HasPrefix(e.Name(), ".") || !e.Type().IsRegular() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return nil, err
		}
		out = append(out, Row{"name": e.Name(), "size": info.Size(), "extension": strings.ToLower(strings.TrimPrefix(filepath.Ext(e.Name()), ".")), "modified": info.ModTime().UTC().Format(time.RFC3339Nano)})
	}
	slices.SortFunc(out, func(a, b Row) int { return strings.Compare(a["name"].(string), b["name"].(string)) })
	return out, nil
}

// Workbook reads the first sheet using its first row as field names.
func Workbook(ctx context.Context, path string) (Rows, error) {
	rows, _, err := readWorkbook(ctx, path)
	return rows, err
}

func readWorkbook(ctx context.Context, path string) (Rows, []string, error) {
	return readSheet(ctx, path, false)
}

func readSheet(ctx context.Context, path string, database bool) (Rows, []string, error) {
	out := Rows{}
	if path == "" {
		return out, nil, nil
	}
	book, err := openWorkbook(path)
	if err != nil {
		return nil, nil, err
	}
	defer book.Close()
	if database && len(book.GetSheetList()) != 1 {
		return nil, nil, errors.New("keep a single worksheet in the database workbook")
	}
	return readRows(ctx, book, book.GetSheetName(0), database)
}

func openWorkbook(path string) (*excelize.File, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 16<<20 {
		return nil, errors.New("select an Excel file up to 16 MiB")
	}
	return excelize.OpenFile(path, excelize.Options{UnzipSizeLimit: 64 << 20, UnzipXMLSizeLimit: 8 << 20})
}

func readRows(ctx context.Context, book *excelize.File, sheet string, database bool) (Rows, []string, error) {
	out := Rows{}
	iter, err := book.Rows(sheet)
	if err != nil {
		return nil, nil, err
	}
	defer iter.Close()
	var names []string
	total := 0
	for n := 0; iter.Next(); n++ {
		if n > maxRows {
			return nil, nil, errors.New("sheet exceeds 5000 rows")
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		cells, err := iter.Columns(excelize.Options{RawCellValue: database})
		if err != nil {
			return nil, nil, err
		}
		if len(cells) > maxColumns {
			return nil, nil, errors.New("sheet exceeds 64 columns")
		}
		if n == 0 {
			for _, cell := range cells {
				name := strings.TrimSpace(cell)
				if name == "" || len(name) > 128 || slices.Contains(names, name) {
					return nil, nil, errors.New("use short, unique column headers in row 1")
				}
				names = append(names, name)
			}
			continue
		}
		if len(cells) == 0 {
			continue
		}
		if len(cells) > len(names) {
			return nil, nil, errors.New("missing column headers in row 1")
		}
		row := Row{}
		for i, key := range names {
			value := ""
			if i < len(cells) {
				value = cells[i]
			}
			total += len(key) + len(value) + 6
			if total > maxBytes {
				return nil, nil, errors.New("sheet data exceeds 2 MiB")
			}
			row[key] = value
		}
		out = append(out, row)
	}
	return out, names, iter.Error()
}

// Revision detects changes made outside Hako before replacing a report.
func Revision(path string) (string, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer f.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(f, 16<<20+1))
	if err != nil {
		return "", err
	}
	if n > 16<<20 {
		return "", errors.New("report exceeds 16 MiB")
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

func columns(rows Rows) ([]string, error) {
	if len(rows) > maxRows {
		return nil, errors.New("report exceeds 5000 rows")
	}
	keys := []string{}
	for _, row := range rows {
		if len(row) == 0 {
			return nil, errors.New("each row needs at least one field")
		}
		for key, v := range row {
			if strings.TrimSpace(key) != key || key == "" || len(key) > 128 {
				return nil, errors.New("use short, non-empty field names without surrounding spaces")
			}
			if !slices.Contains(keys, key) {
				keys = append(keys, key)
			}
			if len(keys) > maxColumns {
				return nil, errors.New("report exceeds 64 columns")
			}
			switch val := v.(type) {
			case string:
				if len(val) > 32767 {
					return nil, errors.New("cell too long")
				}
			case nil, bool, float64, int64, int:
			default:
				return nil, errors.New("cells must be text, numbers, booleans or null")
			}
		}
	}
	slices.Sort(keys)
	return keys, nil
}

func (b Binding) writeReport(ctx context.Context, rows Rows, previousHeaders []string) (string, error) {
	keys, err := columns(rows)
	if err != nil {
		return "", err
	}
	// An empty snapshot clears the records, but the report still has a schema.
	if len(rows) == 0 {
		keys = previousHeaders
	}
	if len(b.Columns) > 0 {
		keys = b.Columns
	}
	book := excelize.NewFile()
	defer book.Close()
	if err = writeRows(ctx, book, book.GetSheetName(0), keys, rows); err != nil {
		return "", err
	}
	return b.commit(ctx, book)
}

func writeRows(ctx context.Context, book *excelize.File, sheet string, keys []string, rows Rows) error {
	var err error
	for j, key := range keys {
		cell, _ := excelize.CoordinatesToCellName(j+1, 1)
		if err = book.SetCellStr(sheet, cell, key); err != nil {
			return err
		}
	}
	for i, row := range rows {
		if err = ctx.Err(); err != nil {
			return err
		}
		for j, key := range keys {
			if row[key] == nil {
				continue
			}
			cell, _ := excelize.CoordinatesToCellName(j+1, i+2)
			if err = book.SetCellValue(sheet, cell, row[key]); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b Binding) commit(ctx context.Context, book *excelize.File) (string, error) {
	path, expected := b.Report, b.Revision
	if path == "" {
		return "", errors.New("no report destination")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".report-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	if err = errors.Join(book.Write(f), f.Sync(), f.Close()); err != nil {
		return "", err
	}
	revision, err := Revision(f.Name())
	if err != nil {
		return "", err
	}
	current, err := Revision(path)
	if err != nil {
		return "", err
	}
	if (len(b.Columns) > 0 || len(b.Sheets) > 0) && current != expected {
		return "", errors.New("the workbook changed in Excel. Wait for the table to refresh and review the row before saving again")
	}
	if current != "" && current != expected {
		return "", errors.New("report edited externally; move it aside before running again")
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	return revision, os.Rename(f.Name(), path)
}

func encode(v any) ([]byte, error) {
	data, err := json.Marshal(v)
	if len(data) > maxBytes {
		return nil, errors.New("data exceeds 2 MiB")
	}
	return data, err
}
