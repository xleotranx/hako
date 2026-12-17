package engine

import (
	"path/filepath"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestExcelReloadAndConflicts(t *testing.T) {
	ctx := t.Context()
	b := Binding{Report: filepath.Join(t.TempDir(), "products.xlsx"), Columns: []string{"sku", "price"}, Script: "return previous"}
	rev, err := b.writeReport(ctx, Rows{{"sku": "A", "price": 5}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	b.Revision = rev
	edit := func(key string) {
		t.Helper()
		f, err := excelize.OpenFile(b.Report)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		for cell, value := range map[string]any{"B2": 12.5, "A3": key, "B3": 6} {
			if err = f.SetCellValue("Sheet1", cell, value); err != nil {
				t.Fatal(err)
			}
		}
		style, err := f.NewStyle(&excelize.Style{NumFmt: 4})
		if err != nil {
			t.Fatal(err)
		}
		if err = f.SetCellStyle("Sheet1", "B2", "B3", style); err != nil {
			t.Fatal(err)
		}
		if err = f.Save(); err != nil {
			t.Fatal(err)
		}
	}
	edit("B")
	changed, err := Revision(b.Report)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.Call(ctx, "report.run", true, nil); err == nil {
		t.Fatal("saved on a stale revision")
	}
	r, err := b.Reload(ctx)
	if err != nil || r.Revision != changed {
		t.Fatal(r, err)
	}
	if rows := r.Data["rows"].([]any); len(rows) != 2 || rows[0].(Row)["price"] != "12.5" {
		t.Fatal(rows)
	}
	for _, file := range []string{b.Report, filepath.Join(filepath.Dir(b.Report), "Backups", "products.xlsx")} {
		if got, err := Revision(file); err != nil || got != changed {
			t.Fatal("unexpected workbook", file, err)
		}
	}
	b.Revision = r.Revision
	if r, err = b.Reload(ctx); err != nil || r.Data != nil {
		t.Fatal("read unchanged file", err)
	}
	edit("A")
	if _, err = b.Reload(ctx); err == nil {
		t.Fatal("accepted duplicate key")
	}
	if _, err = b.Call(ctx, "report.run", true, nil); err == nil {
		t.Fatal("overwrote invalid rows")
	}
	edit("C")
	if r, err = b.Reload(ctx); err != nil || r.Revision == "" {
		t.Fatal("failed to recover", err)
	}
}
