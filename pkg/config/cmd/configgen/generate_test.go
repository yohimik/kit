package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, source string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return contents
}

func TestEndToEndGenerate(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(dir, "go.work")
	workspace := fmt.Sprintf("go 1.25.0\nuse (\n.\n%q\n)\n", filepath.ToSlash(root))
	// Use the sibling module while testing a coordinated release before tagging.
	clockDir := filepath.Join(filepath.Dir(root), "clock")
	if _, err := os.Stat(filepath.Join(clockDir, "go.mod")); err == nil {
		workspace += fmt.Sprintf("replace github.com/yohimik/kit/pkg/clock => %q\n", filepath.ToSlash(clockDir))
	}
	writeFile(t, work, workspace)
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/consumer\ngo 1.25.0\n")
	for _, name := range []string{"model.go", "server.go", "model_test.go"} {
		writeFile(t, filepath.Join(dir, name), string(readFile(t, filepath.Join("testdata", name))))
	}
	writeFile(t, filepath.Join(dir, "inactive.go"), "//go:build ignore\n\npackage example\ntype Config struct{ Bad chan int }")
	invoke := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "go", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK="+work)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go %v: %v\n%s", args, err, out)
		}
	}
	invoke("generate", ".")
	output := filepath.Join(dir, "config_fields.gen.go")
	first := readFile(t, output)
	if err := run(dir, []string{"-type", "Config"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, readFile(t, output)) || bytes.Count(first, []byte("func configgenConfigServerFields(")) != 1 {
		t.Fatalf("unexpected generated code\n%s", first)
	}
	invoke("test", "-count=1", ".")
}

func TestEndToEndRegenerate(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "model.go")
	output := filepath.Join(dir, "fields.go")
	args := []string{"-type", "Model", "-tag", "json", "-output", "fields.go"}
	writeFile(t, source, "package model\ntype Model struct { Value map[string]interface{} `json:\"Σ,omitempty\"` }")
	if err := run(dir, args, io.Discard); err != nil {
		t.Fatal(err)
	}
	if code := string(readFile(t, output)); !strings.Contains(code, `"σ": kitconfig.RawMap(&dst.Value)`) {
		t.Fatalf("wrong key: %s", code)
	}
	writeFile(t, source, "package model\ntype Model struct { Events []string }")
	if err := run(dir, args, io.Discard); err != nil {
		t.Fatal(err)
	}
	good := readFile(t, output)
	if !bytes.Contains(good, []byte("kitconfig.Strings(&dst.Events)")) {
		t.Fatalf("stale output %s", good)
	}
	for _, test := range []struct{ decl, want string }{
		{"type Model struct { A int `json:\"Σ\"`; B int `json:\"ς\"` }", "both map"},
		{"type Model struct { Items map[int]int }", "map key"},
		{"type Model struct { Items map[string]float64 }", "Model.Items"},
		{"type Model struct { Invalid [2]string }", "unsupported"},
		{"type Model struct { Embedded }", "embedded"},
		{"type Model struct { A string `json:abc` }", "invalid"},
		{"type Model struct { A string `json` }", "invalid"},
		{"type Model struct { A string `json:\",setter=missing\"` }", "Model.A"},
		{"type Model struct { A string `json:\",setter=call()\"` }", "setter"},
		{"type Model struct { A string `json:\",setter=custom\"` }; var custom int", "setter"},
		{"type Model struct { A string `json:\",setter=set,setter=set\"` }; func set() {}", "setter"},
		{"type Model struct{}; const ModelFields = 1", "already declared"},
		{"type Model struct{}; func ModelFields() {}", "already declared"},
		{"type Model struct{}; var kitconfig int", "already declared"},
		{"type Model[T any] struct{}", "non-generic"},
		{"type Model int", "struct"},
		{"type Model struct {", "expected"},
	} {
		writeFile(t, source, "package model\n"+test.decl)
		err := run(dir, args, io.Discard)
		if err == nil || !strings.Contains(err.Error(), test.want) || !bytes.Equal(good, readFile(t, output)) {
			t.Fatalf("input %s, error %v", test.decl, err)
		}
	}
}

func TestEndToEndOutputProtection(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "model.go"), "package model\ntype Config struct{}")
	args := []string{"-type", "Config", "-output", "fields.go"}
	output := filepath.Join(dir, "fields.go")
	writeFile(t, output, "package model\n")
	if err := run(dir, args, io.Discard); err == nil || string(readFile(t, output)) != "package model\n" {
		t.Fatalf("handwritten output: %v", err)
	}
	if err := os.Mkdir(filepath.Join(dir, "dir.go"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := run(dir, []string{"-type", "Config", "-output", "dir.go"}, io.Discard); err == nil {
		t.Fatal("accepted directory")
	}
}

func TestEndToEndArguments(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{
		nil, {"-unknown"}, {"-type", "_"}, {"-type", "Model", "-tag", ""},
		{"-type", "Config", "-output", "../escape.go"}, {"-type", "Config", "-output", "foo_test.go"},
		{"-type", "Config"},
	} {
		if err := run(dir, args, io.Discard); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	if err := run(dir, []string{"-help"}, io.Discard); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("help: %v", err)
	}
}

func TestEndToEndCommand(t *testing.T) {
	if os.Getenv("KIT_CONFIGGEN_RUN") == "1" {
		os.Args = []string{"configgen", "-type", "Config"}
		main()
		return
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	runCommand := func() ([]byte, error) {
		cmd := exec.CommandContext(t.Context(), executable, "-test.run=^TestEndToEndCommand$")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "KIT_CONFIGGEN_RUN=1")
		return cmd.CombinedOutput()
	}
	if output, err := runCommand(); err == nil || !bytes.Contains(output, []byte("no buildable Go source files")) {
		t.Fatalf("empty package: %v, %s", err, output)
	}
	writeFile(t, filepath.Join(dir, "model.go"), "package model\ntype Config struct { Name string `json:\"other\"` }")
	if output, err := runCommand(); err != nil {
		t.Fatalf("generation: %v, %s", err, output)
	}
	if source := readFile(t, filepath.Join(dir, "config_fields.gen.go")); !bytes.Contains(source, []byte(`"name": kitconfig.String`)) {
		t.Fatalf("wrong default key: %s", source)
	}
}
