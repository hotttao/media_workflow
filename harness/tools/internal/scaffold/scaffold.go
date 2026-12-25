// Package scaffold renders repository templates in a private staging directory.
package scaffold

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"
)

var projectName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// Root supports both a binary invoked at the repository root and go -C harness run.
func Root() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if filepath.Base(dir) == "harness" {
		dir = filepath.Dir(dir)
	}
	if _, err := os.Stat(filepath.Join(dir, "internal", "templates")); err != nil {
		return "", fmt.Errorf("run from the repository root: %w", err)
	}
	return dir, nil
}

func ValidateName(name string) error {
	if !projectName.MatchString(name) {
		return fmt.Errorf("expected a snake_case directory name, got %q", name)
	}
	return nil
}

// Output maps a file or directory under the template to a repository path.
type Output struct {
	Source string
	Target string
}

// Create publishes only new paths, after every template and build step succeeds.
func Create(root, kind string, data any, outputs []Output, build func(stage string) ([]string, error)) error {
	stage, err := os.MkdirTemp(root, ".scaffold-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)

	var targets []string
	for _, out := range outputs {
		if err := available(root, out.Target); err != nil {
			return err
		}
		targets = append(targets, out.Target)
		src := filepath.Join(root, "internal", "templates", kind, out.Source)
		if err := render(src, filepath.Join(stage, out.Target), data); err != nil {
			return fmt.Errorf("render %s: %w", src, err)
		}
	}
	if build != nil {
		generated, err := build(stage)
		if err != nil {
			return err
		}
		targets = append(targets, generated...)
	}

	for _, rel := range targets {
		if err := available(root, rel); err != nil {
			return err
		}
		if _, err := os.Lstat(filepath.Join(stage, rel)); err != nil {
			return err
		}
	}
	for i, rel := range targets {
		target := filepath.Join(root, rel)
		err := available(root, rel)
		if err == nil {
			err = os.MkdirAll(filepath.Dir(target), 0755)
		}
		if err == nil {
			err = os.Rename(filepath.Join(stage, rel), target)
		}
		if err != nil {
			for _, prior := range targets[:i] {
				if undo := os.Rename(filepath.Join(root, prior), filepath.Join(stage, prior)); undo != nil {
					return fmt.Errorf("publish %s: %w; rollback: %v", rel, err, undo)
				}
			}
			return err
		}
	}
	return nil
}

func available(root, target string) error {
	if !filepath.IsLocal(target) || target == "." {
		return fmt.Errorf("invalid output path: %s", target)
	}
	for path := target; path != "."; path = filepath.Dir(path) {
		info, err := os.Lstat(filepath.Join(root, path))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if path == target || !info.IsDir() {
			return fmt.Errorf("refusing to overwrite %s", path)
		}
	}
	return nil
}

func render(src, dst string, data any) error {
	return filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("expected regular template file: %s", path)
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		out := filepath.Join(dst, strings.TrimSuffix(rel, ".tmpl"))
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.HasSuffix(path, ".tmpl") {
			t, err := template.New(rel).Option("missingkey=error").Parse(string(content))
			if err != nil {
				return err
			}
			var rendered bytes.Buffer
			if err := t.Execute(&rendered, data); err != nil {
				return err
			}
			content = rendered.Bytes()
		}
		if err := os.MkdirAll(filepath.Dir(out), 0755); err != nil {
			return err
		}
		return os.WriteFile(out, content, 0644)
	})
}
