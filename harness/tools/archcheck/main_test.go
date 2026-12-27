package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSharedHertzModulesOutsideService(t *testing.T) {
	for _, imp := range []string{
		"media_infra/internal/hertz_gen/model/identity/user",
		"media_infra/internal/hertz_infra/serverhertz",
		"media_agent/internal/hertz_gen/model/workflow/job",
		"media_agent/internal/hertz_infra/serverhertz",
	} {
		if got := checkLayerRules(GoPackage{}, "biz/domain/user", imp, "", false); len(got) == 0 {
			t.Errorf("domain accepted shared dependency %s", imp)
		}
		if got := checkLayerRules(GoPackage{}, "biz/shared/client", imp, "", false); len(got) != 0 {
			t.Errorf("client adapter rejected %s: %v", imp, got)
		}
	}
}

// Exercise the actual CLI in a multi-module workspace. A path normalization
// regression must not silently accept domain -> client/repository imports.
func TestArchitectureCLIInWorkspace(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "archcheck")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %s %v", out, err)
	}
	for _, tc := range []struct {
		name, layer string
		rejected    bool
	}{
		{"domain-to-client", "biz/client/remote", true},
		{"domain-to-repository", "biz/dal/repo/results", true},
		{"domain-to-shared", "biz/shared/value", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			files := map[string]string{
				"go.work":                           "go 1.26.3\nuse ./worker\n",
				"worker/go.mod":                     "module arch.example/worker\ngo 1.26.3\n",
				"worker/biz/domain/task/task.go":    "package task\nimport _ \"arch.example/worker/" + tc.layer + "\"\n",
				"worker/" + tc.layer + "/target.go": "package target\n",
			}
			for name, data := range files {
				path := filepath.Join(root, name)
				if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(data), 0644); err != nil {
					t.Fatal(err)
				}
			}
			git := exec.Command("git", "init", "-q", root)
			if out, err := git.CombinedOutput(); err != nil {
				t.Fatalf("git: %s %v", out, err)
			}
			cmd := exec.Command(binary)
			cmd.Dir = filepath.Join(root, "worker")
			cmd.Env = append(os.Environ(), "GOWORK="+filepath.Join(root, "go.work"))
			out, err := cmd.CombinedOutput()
			if tc.rejected {
				if err == nil || !strings.Contains(string(out), "domain-must-not-import-outer-layers") {
					t.Fatalf("expected dependency rejection: %s %v", out, err)
				}
			} else if err != nil || !strings.Contains(string(out), "architecture check passed") {
				t.Fatalf("allowed dependency rejected: %s %v", out, err)
			}
		})
	}
}

func TestServiceIDLPaths(t *testing.T) {
	root := t.TempDir()
	for file, pkg := range map[string]string{
		"api.proto":                         "api",
		"google/api/http.proto":             "google.golang.org/genproto/googleapis/api/annotations",
		"openapiv3/OpenAPIv3.proto":         "github.com/google/gnostic/openapiv3;openapi_v3",
		"control_plane/workspace_tag.proto": "control_plane/workspace_tag",
		"identity/user.proto":               "identity/user;user",
		"identity/team.proto":               "identity",
		"identity/team_member.proto":        "control_plane/team_member",
		"identity/user_profile.proto":       "",
	} {
		path := filepath.Join(root, "idl", file)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		text := ""
		if pkg != "" {
			text = "option go_package = \"" + pkg + "\";"
		}
		if err := os.WriteFile(path, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := checkStrictProtoGoPackageRules(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"identity/team", "identity/team_member", "identity/user_profile"}
	if len(got) != len(want) {
		t.Fatalf("unexpected violations: %+v", got)
	}
	for i, expected := range want {
		if got[i].Expected != expected || got[i].File != "idl/"+expected+".proto" {
			t.Errorf("expected %q, got %+v", expected, got[i])
		}
	}
}
