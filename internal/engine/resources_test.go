package engine

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResources(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.xlsx")
	rows := Rows{{"name": "=1+1", "size": 42}, {"name": "another", "size": 2}}
	b := Binding{Report: path}
	rev, err := b.writeReport(t.Context(), rows, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Workbook(t.Context(), path)
	if err != nil || len(got) != 2 || got[0]["name"] != "=1+1" || got[1]["size"] != "2" {
		t.Fatal(got, err)
	}
	if err = os.Symlink(path, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	files, err := Folder(t.Context(), dir)
	if err != nil || len(files) != 1 || files[0]["extension"] != "xlsx" {
		t.Fatal(files, err)
	}
	if _, err = b.writeReport(t.Context(), nil, nil); err == nil {
		t.Fatal("overwrote externally changed file")
	}
	b.Revision = rev
	if _, err = b.writeReport(t.Context(), nil, []string{"name", "size"}); err != nil {
		t.Fatal(err)
	}
}
