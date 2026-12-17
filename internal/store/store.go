// Package store keeps the user's apps as files, one for each app, with what the
// user entered in it.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// App is an app that the user built.
type App struct {
	Workflow *Workflow      `json:"workflow,omitempty"`
	ID       string         `json:"id"` // the file's name; a later app has a greater one
	Title    string         `json:"title"`
	Request  string         `json:"request"`         // what the user asked for
	Source   string         `json:"source"`          // in OpenUI Lang
	State    map[string]any `json:"state,omitempty"` // what the user entered
}

const ext = ".json"

// Store keeps apps in a folder. With Dir "" it keeps nothing.
type Store struct{ Dir string }

func (s Store) path(id string) (string, error) {
	if id == "" || filepath.Base(id) != id || strings.HasPrefix(id, ".") {
		return "", fmt.Errorf("store: %q can't name a file", id)
	}
	return filepath.Join(s.Dir, id+ext), nil
}

// List returns the apps, the latest first. It leaves out the files that can't
// be read, and tells of them in err.
func (s Store) List() (apps []App, err error) {
	if s.Dir == "" {
		return nil, nil
	}
	files, err := os.ReadDir(s.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	for _, f := range files {
		id, ok := strings.CutSuffix(f.Name(), ext)
		if !ok || f.IsDir() || strings.HasPrefix(id, ".") {
			continue
		}
		raw, readErr := os.ReadFile(filepath.Join(s.Dir, f.Name()))
		var a App
		if readErr == nil {
			readErr = json.Unmarshal(raw, &a)
		}
		if readErr != nil {
			err = errors.Join(err, fmt.Errorf("%s: %w", f.Name(), readErr))
			continue
		}
		a.ID = id
		apps = append(apps, a)
	}
	slices.SortFunc(apps, func(a, b App) int { return strings.Compare(b.ID, a.ID) })
	return apps, err
}

// Save writes a. The file is whole at any time, the old one or the new one.
func (s Store) Save(a App) error {
	if s.Dir == "" {
		return nil
	}
	path, err := s.path(a.ID)
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(s.Dir, ".saving-*")
	if err != nil {
		return err
	}
	_, err = f.Write(raw)
	if err = errors.Join(err, f.Sync(), f.Close()); err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// Delete removes the app with id, if there is one.
func (s Store) Delete(id string) error {
	if s.Dir == "" {
		return nil
	}
	path, err := s.path(id)
	if err != nil {
		return err
	}
	if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Workflow is optional. The host resolves bindings from user requests or the editor.
type Workflow struct {
	Sheets      map[string][]string `json:"sheets,omitempty"`
	Columns     []string            `json:"columns,omitempty"` // Excel database fields, primary key first
	Folder      string              `json:"folder,omitempty"`
	Workbook    string              `json:"workbook,omitempty"`
	Script      string              `json:"script"`
	Trigger     string              `json:"trigger,omitempty"`
	Revision    string              `json:"revision,omitempty"`
	Fingerprint string              `json:"fingerprint,omitempty"`
	History     []string            `json:"history,omitempty"`
}
