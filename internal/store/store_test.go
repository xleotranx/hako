package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStore(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "apps")}
	if apps, err := s.List(); len(apps) != 0 || err != nil {
		t.Fatalf("at first: %v, %v", apps, err)
	}
	for _, a := range []App{
		{ID: "app-1", Title: "One", Source: "x", State: map[string]any{"$n": 1.0}},
		{ID: "app-2", Title: "Two"},
		{ID: "app-1", Title: "First", Source: "x", State: map[string]any{"$n": 2.0}},
	} {
		if err := s.Save(a); err != nil {
			t.Fatal(err)
		}
	}
	apps, err := s.List()
	if err != nil || len(apps) != 2 || apps[0].ID != "app-2" || apps[1].Title != "First" || apps[1].State["$n"] != 2.0 {
		t.Errorf("apps = %+v, %v", apps, err)
	}
	// One broken file doesn't hide the others.
	if err := os.WriteFile(filepath.Join(s.Dir, "app-3.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if apps, err := s.List(); len(apps) != 2 || err == nil {
		t.Errorf("with a broken file: %d apps, %v", len(apps), err)
	}
	if err := s.Delete("app-2"); err != nil {
		t.Error(err)
	}
	if err := s.Delete("app-2"); err != nil {
		t.Errorf("deleting it twice: %v", err)
	}
	for _, id := range []string{"", "..", "../x", "a/b"} {
		if s.Save(App{ID: id}) == nil || s.Delete(id) == nil {
			t.Errorf("%q names a file", id)
		}
	}
	if left, _ := os.ReadDir(s.Dir); len(left) != 2 {
		t.Errorf("files left: %v", left)
	}
}
