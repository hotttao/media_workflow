package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServerTemplate(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(filepath.Join(root, "internal/templates/server"), os.DirFS("../../../internal/templates/server")); err != nil {
		t.Fatal(err)
	}
	const dir = "deploy/dockerfile.d/0002_services/"
	if err := os.MkdirAll(filepath.Join(root, dir), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, dir, "0007_other.Dockerfile"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := nextDockerfile(root, "other"); err == nil {
		t.Fatal("accepted duplicate Dockerfile")
	}
	err := generate(root, "demo_api", "demo-api", "8081", false, func(root, stage, module string) error {
		for file, want := range map[string]string{
			"demo_api/main.go":                                  ":8081",
			"demo_api/go.mod":                                   "module media_infra/demo_api",
			"idl/demo_api/health.proto":                         `go_package = "demo_api/health"`,
			dir + "0008_demo_api.Dockerfile":                    "EXPOSE 8081",
			"deploy/docker-compose/docker-compose.demo_api.yml": dir + "0008_demo_api.Dockerfile",
		} {
			data, err := os.ReadFile(filepath.Join(stage, file))
			if err != nil || !strings.Contains(string(data), want) {
				t.Errorf("%s should contain %q: %v", file, want, err)
			}
		}
		for _, sub := range []string{"", "model"} {
			if err := os.MkdirAll(filepath.Join(stage, "internal/hertz_gen", sub, module), 0755); err != nil {
				return err
			}
		}
		api := filepath.Join(stage, "internal/hertz_gen/model/api/api.pb.go")
		if err := os.MkdirAll(filepath.Dir(api), 0755); err != nil {
			return err
		}
		return os.WriteFile(api, []byte("package api"), 0644)
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "internal/hertz_gen/model/api/api.pb.go")); err != nil {
		t.Fatalf("missing generated shared dependency: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(root, "demo_api")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, dir, "0008_demo_api.Dockerfile")); err != nil {
		t.Fatal(err)
	}
	if err := generate(root, "demo_api", "demo-api", "8081", false, build); err == nil || !strings.Contains(err.Error(), "idl/demo_api") {
		t.Fatalf("expected existing IDL to be protected, got %v", err)
	}
}

func TestReuseSharedModels(t *testing.T) {
	root, stage := t.TempDir(), t.TempDir()
	const model = "internal/hertz_gen/model/api/api.pb.go"
	for _, dir := range []string{root, stage} {
		path := filepath.Join(dir, model)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("package api"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	paths, err := generatedPaths(root, stage, "demo_api")
	if err != nil || len(paths) != 2 {
		t.Fatalf("shared model should be reused: %v, %v", paths, err)
	}
	if err := os.WriteFile(filepath.Join(root, model), []byte("local version"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := generatedPaths(root, stage, "demo_api"); err == nil || !strings.Contains(err.Error(), model) {
		t.Fatalf("expected conflict for %s, got %v", model, err)
	}
}

func TestFromIDL(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(filepath.Join(root, "internal/templates/server"), os.DirFS("../../../internal/templates/server")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "deploy/dockerfile.d/0002_services"), 0755); err != nil {
		t.Fatal(err)
	}
	write := func(dir, name, body string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	contains := func(dir, name, want string) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || !strings.Contains(string(data), want) {
			t.Fatalf("%s should contain %q: %v", name, want, err)
		}
	}
	original := map[string]string{
		"demo/.hz":                      "original hz options",
		"demo/README.md":                "existing documentation",
		"demo/migrations/000001.up.sql": "SELECT 1;",
		"demo/biz/handler/.gitkeep":     "",
		"idl/demo/example.proto":        "service Example {}",
	}
	for name, body := range original {
		write(root, name, body)
	}
	prepare := func(root, stage, module string) error {
		contains(stage, "demo/.hz", original["demo/.hz"])
		contains(stage, "idl/demo/example.proto", original["idl/demo/example.proto"])
		contains(stage, "demo/main.go", "serverhertz.Health")
		write(stage, "demo/go.sum", "sum")
		write(stage, "demo/biz/handler/example/handler.go", "package example")
		write(stage, "demo/biz/router/register.go", "package router")
		write(stage, "internal/hertz_gen/demo/client.go", "package client")
		write(stage, "internal/hertz_gen/model/demo/model.go", "package model")
		return nil
	}
	write(root, "demo/biz/handler/existing.go", "package existing")
	if err := generate(root, "demo", "demo", "18001", true, prepare); err == nil || !strings.Contains(err.Error(), "existing.go") {
		t.Fatalf("expected Go source protection, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "demo/main.go")); !os.IsNotExist(err) {
		t.Fatal("partial publication")
	}
	if err := os.Remove(filepath.Join(root, "demo/biz/handler/existing.go")); err != nil {
		t.Fatal(err)
	}
	if err := generate(root, "demo", "demo", "18001", true, prepare); err != nil {
		t.Fatal(err)
	}
	for name, body := range original {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || string(data) != body {
			t.Fatalf("unexpected change to %s: %v", name, err)
		}
	}
	contains(root, "demo/biz/handler/example/handler.go", "package example")
	contains(root, "demo/biz/router/register.go", "package router")
	contains(root, "demo/go.sum", "sum")
	if _, err := os.Stat(filepath.Join(root, "idl/demo/health.proto")); !os.IsNotExist(err) {
		t.Fatal("created an extra business IDL")
	}
}

func TestWorkspaceRegistration(t *testing.T) {
	root := t.TempDir()
	if err := addToWorkspace(root, "demo"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.work")); !os.IsNotExist(err) {
		t.Fatal("created an unsolicited workspace")
	}
	if err := os.Mkdir(filepath.Join(root, "demo"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "demo/go.mod"), []byte("module media_infra/demo\n\ngo 1.23\n"), 0644); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(root, "go.work")
	if err := os.WriteFile(work, []byte("go 1.23\n"), 0644); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := addToWorkspace(root, "demo"); err != nil {
			t.Fatal(err)
		}
	}
	content, err := os.ReadFile(work)
	if err != nil || strings.Count(string(content), "./demo") != 1 {
		t.Fatalf("workspace registration: %s, %v", content, err)
	}
}
