package scaffold

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCreateDoesNotPublishPartialResults(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "internal/templates/server")
	if err := os.MkdirAll(source, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "main.go.tmpl"), []byte("package {{.Name}}"), 0644); err != nil {
		t.Fatal(err)
	}
	outputs := []Output{{Source: ".", Target: "demo"}}
	badBuild := errors.New("failed build")
	for _, tc := range []struct {
		name  string
		data  map[string]string
		build func(string) ([]string, error)
	}{
		{"missing template data", nil, nil},
		{"failed build", map[string]string{"Name": "main"}, func(string) ([]string, error) { return nil, badBuild }},
		{"missing generated directory", map[string]string{"Name": "main"}, func(string) ([]string, error) { return []string{"generated"}, nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := Create(root, "server", tc.data, outputs, tc.build); err == nil {
				t.Fatal("unexpected success")
			}
			entries, err := os.ReadDir(root)
			if err != nil || len(entries) != 1 || entries[0].Name() != "internal" {
				t.Fatalf("unexpected files: %v, %v", entries, err)
			}
		})
	}
}

func TestValidateName(t *testing.T) {
	for _, name := range []string{"", ".", "../test", "/tmp/example", "a-b", "test/x", "demo api"} {
		if ValidateName(name) == nil {
			t.Errorf("invalid project name %q accepted", name)
		}
	}
	if err := ValidateName("demo_api2"); err != nil {
		t.Error(err)
	}
}
