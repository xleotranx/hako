package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// CheckColumns validates a model-declared Excel table before provisioning it.
func CheckColumns(names []string) error {
	if len(names) == 0 || len(names) > maxColumns {
		return errors.New("provide 1 to 64 Excel columns, unique key first")
	}
	for i, name := range names {
		if name == "" || strings.TrimSpace(name) != name || len(name) > 128 || slices.Contains(names[:i], name) {
			return errors.New("use distinct, non-empty column names")
		}
	}
	return nil
}

func validateTable(rows Rows, names []string) error {
	if err := CheckColumns(names); err != nil {
		return err
	}
	seen := map[string]bool{}
	for i, row := range rows {
		if len(row) != len(names) {
			return fmt.Errorf("row %d must match the workbook columns", i+2)
		}
		for _, name := range names {
			if _, ok := row[name]; !ok {
				return fmt.Errorf("row %d is missing %s", i+2, name)
			}
		}
		value := row[names[0]]
		key := strings.TrimSpace(fmt.Sprint(value))
		if value == nil || key == "" || seen[key] {
			return fmt.Errorf("row %d needs a unique %s", i+2, names[0])
		}
		seen[key] = true
	}
	return nil
}

func (b Binding) readTable(ctx context.Context) (Rows, []string, error) {
	rows, headers, err := readSheet(ctx, b.Report, len(b.Columns) > 0)
	if err != nil || len(b.Columns) == 0 {
		return rows, headers, err
	}
	if !slices.Equal(headers, b.Columns) {
		return nil, nil, fmt.Errorf("expected Excel headers %s", strings.Join(b.Columns, ", "))
	}
	return rows, headers, validateTable(rows, b.Columns)
}

// Reload validates external edits and refreshes derived sales fields without
// running the app script. Only accept stable snapshots with matching columns.
func (b Binding) Reload(ctx context.Context) (Result, error) {
	if len(b.Columns) == 0 && len(b.Sheets) == 0 {
		return Result{}, errors.New("no Excel database configured")
	}
	next, err := Revision(b.Report)
	if err != nil || next == b.Revision {
		return Result{}, err
	}
	if next == "" {
		return Result{}, os.ErrNotExist
	}
	var rows Rows
	var all tables
	changed := false
	if len(b.Sheets) > 0 {
		all, err = b.readTables(ctx)
		if err == nil && b.isSales() {
			changed, err = reconcileSales(all)
		}
	} else {
		rows, _, err = b.readTable(ctx)
	}
	if err != nil {
		return Result{}, err
	}
	// A database save writes plain cells. Retain the last external workbook
	// including its formatting before accepting it as the new baseline.
	if err = backupExternal(ctx, b.Report, next); err != nil {
		return Result{}, err
	}
	current, err := Revision(b.Report)
	if err != nil || current != next {
		return Result{}, err
	}
	if changed {
		b.Revision = next
		next, err = b.writeTables(ctx, all)
		if err != nil {
			return Result{}, err
		}
	}
	r, err := result(rows, nil)
	r.Revision = next
	return r, err
}

func backupExternal(ctx context.Context, path, expected string) error {
	dir := filepath.Join(filepath.Dir(path), "Backups")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close()
	temp, err := os.CreateTemp(dir, ".import-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, err = io.Copy(temp, io.LimitReader(src, 16<<20+1))
	if err = errors.Join(err, temp.Sync(), temp.Close(), ctx.Err()); err != nil {
		return err
	}
	hash, err := Revision(temp.Name())
	if err != nil {
		return err
	}
	if hash != expected {
		return errors.New("workbook is being saved; retrying")
	}
	return os.Rename(temp.Name(), filepath.Join(dir, filepath.Base(path)))
}
