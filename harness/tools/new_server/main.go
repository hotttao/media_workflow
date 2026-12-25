// new_server renders internal/templates/server and generates Hertz code.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"media_infra/harness/tools/internal/scaffold"
)

type server struct {
	Module, App, Port string
	Image, Dockerfile string
	FromIDL           bool
}

func main() {
	fromIDL := flag.Bool("from-idl", false, "initialize a pre-existing .hz skeleton using its business IDLs")
	flag.Parse()
	if flag.NArg() != 3 {
		log.Fatal("usage: new_server [--from-idl] <module> <app> <port>")
	}
	root, err := scaffold.Root()
	if err != nil {
		log.Fatal(err)
	}
	module, app, port := flag.Arg(0), flag.Arg(1), flag.Arg(2)
	if err := generate(root, module, app, port, *fromIDL, build); err != nil {
		log.Fatal(err)
	}
	if err := addToWorkspace(root, module); err != nil {
		log.Fatalf("created %s, but could not update go.work: %v (run go work use ./%s)", module, err, module)
	}
	fmt.Printf("go -C %s run .\nGET http://127.0.0.1:%s/health\n", module, port)
}

func addToWorkspace(root, module string) error {
	work := filepath.Join(root, "go.work")
	if _, err := os.Stat(work); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	cmd := exec.Command("go", "work", "use", "./"+module)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOWORK="+work)
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func generate(root, module, app, port string, fromIDL bool, prepare func(string, string, string) error) error {
	if err := scaffold.ValidateName(module); err != nil {
		return err
	}
	if module == "model" || module == "api" || module == "postgres" {
		return fmt.Errorf("reserved service name: %s", module)
	}
	if !regexp.MustCompile(`^[a-z][a-z0-9-]*$`).MatchString(app) {
		return fmt.Errorf("expected a kebab-case application name, got %q", app)
	}
	n, err := strconv.Atoi(port)
	if err != nil || n <= 1024 || n > 65535 || port != strconv.Itoa(n) {
		return fmt.Errorf("port must be an integer from 1025 to 65535")
	}
	dockerfile, err := nextDockerfile(root, module)
	if err != nil {
		return err
	}
	data := server{
		Module: module, App: app, Port: port, FromIDL: fromIDL,
		Image: strings.ReplaceAll(module, "_", "-"), Dockerfile: dockerfile,
	}
	outputs := []scaffold.Output{
		{Source: "deploy/service.Dockerfile.tmpl", Target: dockerfile},
		{Source: "deploy/service.Dockerfile.dockerignore.tmpl", Target: dockerfile + ".dockerignore"},
		{Source: "deploy/compose.yml.tmpl", Target: "deploy/docker-compose/docker-compose." + module + ".yml"},
	}
	if fromIDL {
		// Existing directories and contracts stay in place. Stage only the
		// process entry point and module, then publish new Go files individually.
		for _, name := range []string{"main.go", "main_test.go", "go.mod"} {
			outputs = append(outputs, scaffold.Output{Source: "service/" + name + ".tmpl", Target: module + "/" + name})
		}
	} else {
		outputs = append([]scaffold.Output{
			{Source: "service", Target: module},
			{Source: "idl", Target: "idl/" + module},
		}, outputs...)
	}
	return scaffold.Create(root, "server", data, outputs, func(stage string) ([]string, error) {
		if fromIDL {
			if err := stageSkeleton(root, stage, module); err != nil {
				return nil, err
			}
		}
		if err := prepare(root, stage, module); err != nil {
			return nil, err
		}
		paths, err := generatedPaths(root, stage, module)
		if err != nil || !fromIDL {
			return paths, err
		}
		paths = append(paths, module+"/go.sum")
		err = fs.WalkDir(os.DirFS(stage), module+"/biz", func(path string, entry fs.DirEntry, err error) error {
			if err == nil && !entry.IsDir() {
				paths = append(paths, path)
			}
			return err
		})
		return paths, err
	})
}

func stageSkeleton(root, stage, module string) error {
	base := filepath.Join(root, module)
	if err := filepath.WalkDir(base, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(path, ".go") {
			return fmt.Errorf("existing Go source %s: use make hz-gen %s instead", path, module)
		}
		return err
	}); err != nil {
		return err
	}
	hz, err := os.ReadFile(filepath.Join(base, ".hz"))
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(stage, module, ".hz"), hz, 0644); err != nil {
		return err
	}
	dir := filepath.Join(root, "idl", module)
	protos, err := filepath.Glob(filepath.Join(dir, "*.proto"))
	if err != nil || len(protos) == 0 {
		return fmt.Errorf("expected business IDLs in %s", dir)
	}
	return os.CopyFS(filepath.Join(stage, "idl", module), os.DirFS(dir))
}

// hz generates both the service packages and the shared annotation packages.
// Reuse identical shared files, never overwrite local or incompatible versions.
func generatedPaths(root, stage, module string) ([]string, error) {
	const models = "internal/hertz_gen/model"
	paths := []string{"internal/hertz_gen/" + module, models + "/" + module}
	err := filepath.WalkDir(filepath.Join(stage, models), func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(stage, file)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if rel == filepath.Join(models, module) {
				return filepath.SkipDir
			}
			return nil
		}
		previous, err := os.ReadFile(filepath.Join(root, rel))
		if os.IsNotExist(err) {
			paths = append(paths, rel)
			return nil
		}
		if err != nil {
			return err
		}
		next, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		if !bytes.Equal(previous, next) {
			return fmt.Errorf("shared model %s differs from the generated version; review it before retrying", rel)
		}
		return nil
	})
	return paths, err
}

func nextDockerfile(root, module string) (string, error) {
	const dir = "deploy/dockerfile.d/0002_services"
	entries, err := os.ReadDir(filepath.Join(root, dir))
	if err != nil {
		return "", err
	}
	// A removed Dockerfile still owns its number. Exported trees have no
	// history, so they can only use the numbers present on disk.
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		prefix, name, _ := strings.Cut(entry.Name(), "_")
		if len(prefix) == 4 && name == module+".Dockerfile" {
			return "", fmt.Errorf("Dockerfile exists: %s", entry.Name())
		}
		names = append(names, entry.Name())
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
		history, err := exec.Command("git", "-C", root, "log", "--all", "--format=", "--name-only", "--", dir).Output()
		if err != nil {
			return "", fmt.Errorf("read Dockerfile history: %w", err)
		}
		for _, path := range strings.Split(string(history), "\n") {
			names = append(names, filepath.Base(path))
		}
	}
	max := 0
	for _, file := range names {
		prefix, _, ok := strings.Cut(file, "_")
		if !ok || len(prefix) != 4 {
			continue
		}
		if n, err := strconv.Atoi(prefix); err == nil && n > max {
			max = n
		}
	}
	if max == 9999 {
		return "", fmt.Errorf("no free four-digit Dockerfile number in %s", dir)
	}
	return fmt.Sprintf("%s/%04d_%s.Dockerfile", dir, max+1, module), nil
}

func build(root, stage, module string) error {
	// Use the same versions and Make rules as normal generation, without
	// writing to the existing module or regenerating other services.
	const shared = "internal/hertz_gen"
	if err := os.MkdirAll(filepath.Join(stage, shared), 0755); err != nil {
		return err
	}
	for _, entry := range []string{"go.mod", "go.sum", "hertz_infra"} {
		if err := os.Symlink(filepath.Join(root, "internal", entry), filepath.Join(stage, "internal", entry)); err != nil {
			return err
		}
	}
	for _, file := range []string{"go.mod", "go.sum"} {
		content, err := os.ReadFile(filepath.Join(root, shared, file))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(stage, shared, file), content, 0644); err != nil {
			return err
		}
	}
	for _, entry := range []string{"api.proto", "google"} {
		if err := os.Symlink(filepath.Join(root, "idl", entry), filepath.Join(stage, "idl", entry)); err != nil {
			return err
		}
	}
	run := func(dir, command string, args ...string) error {
		cmd := exec.Command(command, args...)
		cmd.Dir = dir
		// The staged module isn't in the parent workspace. Validate its
		// local replacements exactly as in a standalone container build.
		cmd.Env = append(os.Environ(), "GOWORK=off")
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%s %s: %w", command, strings.Join(args, " "), err)
		}
		return nil
	}
	if err := run(stage, "make", "-f", filepath.Join(root, "deploy/idl.mk"), "hz-gen",
		"SERVICES="+module, "SERVICE="+module); err != nil {
		return err
	}
	service := filepath.Join(stage, module)
	if err := run(service, "gofmt", "-w", "main.go", "main_test.go"); err != nil {
		return err
	}
	if err := run(service, "go", "mod", "tidy"); err != nil {
		return err
	}
	if err := run(service, "go", "test", "./..."); err != nil {
		return err
	}
	return run(service, "go", "build", "-o", filepath.Join(stage, ".build-check"), ".")
}
