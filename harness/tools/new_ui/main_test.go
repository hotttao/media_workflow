package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCreateUIFromTemplate(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "internal/templates/ui")
	if err := os.CopyFS(source, os.DirFS("../../../internal/templates/ui")); err != nil {
		t.Fatal(err)
	}
	// A local template edit must be reflected without rebuilding the tool.
	if err := os.WriteFile(filepath.Join(source, "marker.tmpl"), []byte("{{.Name}}"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := createUI(root, "ui_demo"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"package.json", "package-lock.json"} {
		b, err := os.ReadFile(filepath.Join(root, "ui_demo", name))
		var manifest struct{ Name string }
		if err != nil || json.Unmarshal(b, &manifest) != nil || manifest.Name != "@media-infra/ui-demo" {
			t.Fatalf("invalid %s: %v, %q", name, err, manifest.Name)
		}
	}
	marker := filepath.Join(root, "ui_demo/marker")
	if b, err := os.ReadFile(marker); err != nil || string(b) != "ui_demo" {
		t.Fatalf("unexpected template result: %q, %v", b, err)
	}
	if err := os.WriteFile(marker, []byte("local edit"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := createUI(root, "ui_demo"); err == nil {
		t.Fatal("accepted an existing project")
	}
	if b, err := os.ReadFile(marker); err != nil || string(b) != "local edit" {
		t.Fatal("overwrote a local edit")
	}
}
