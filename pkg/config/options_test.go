package config_test

import (
	"testing"

	"github.com/yohimik/kit/pkg/clock"
	"github.com/yohimik/kit/pkg/config"
)

func TestEndToEndOptionSnapshots(t *testing.T) {
	keys := []string{"port"}
	env := []string{"API_PORT=8080"}
	binding := config.NewEnvBinding(config.EnvBindingOptions{Keys: keys, Prefix: "API_", Environ: env})
	shell := config.NewShell(config.ShellOptions{Env: env})
	isolated := config.NewCgroupShell(config.CgroupShellOptions{Shell: shell})
	keys[0], env[0] = "changed", "API_PORT=0"
	if shell.Env[0] != "API_PORT=8080" {
		t.Fatal("shell kept the caller's environment slice")
	}
	shell.Env[0] = "API_PORT=1"
	if isolated.Shell.Env[0] != "API_PORT=8080" {
		t.Fatal("isolated shell shares its environment")
	}
	if config.NewShell(config.ShellOptions{}).Env != nil || config.NewShell(config.ShellOptions{Env: []string{}}).Env == nil {
		t.Fatal("lost the difference between inherited and empty environments")
	}
	values, _, err := config.NewLoader(config.Options{}).ReadSettings(t.Context(), "", config.Sources{Environment: binding})
	if err != nil || values["port"] != "8080" {
		t.Fatalf("bindings: %v, %v", values, err)
	}

	files := []string{"app.json"}
	tree := config.NewTree(config.TreeOptions{Root: map[string]any{"server": values}, Files: files})
	files[0], values["port"] = "changed", "0"
	if tree.Files[0] != "app.json" || tree.Root["server"].(map[string]any)["port"] != "8080" {
		t.Fatalf("tree shares input: %+v", tree)
	}
}

func TestEndToEndEmptyTreeOptions(t *testing.T) {
	omitted := config.NewTree(config.TreeOptions{})
	empty := config.NewTree(config.TreeOptions{Root: map[string]any{}, Files: []string{}})
	if omitted.Root != nil || omitted.Files != nil || empty.Root == nil || empty.Files == nil {
		t.Fatalf("omitted %#v, explicit empty %#v", omitted, empty)
	}
}

func TestEndToEndConditionClock(t *testing.T) {
	first := clock.NewMock(clock.MockOptions{})
	second := clock.NewMock(clock.MockOptions{})
	shared := config.NewCgroupShell(config.CgroupShellOptions{Parent: "worker"})
	for _, source := range []clock.Clockx{first, second} {
		opts := config.NewLoader(config.Options{Clock: source, Condition: &shared}).Options()
		bound := opts.Condition.(*config.CgroupShell)
		if bound.Clock != source || bound.Parent != shared.Parent || shared.Clock != nil {
			t.Fatal("a loader replaced another loader's clock")
		}
		opts = config.NewLoader(config.Options{Clock: source, Condition: shared}).Options()
		if opts.Condition.(config.CgroupShell).Clock != source {
			t.Fatal("condition did not inherit the loader clock")
		}
	}
	shared.Clock = first
	opts := config.NewLoader(config.Options{Clock: second, Condition: &shared}).Options()
	if opts.Condition != &shared || shared.Clock != first {
		t.Fatal("overrode an explicit condition clock")
	}
	opts = config.NewLoader(config.Options{Clock: second, Condition: shared}).Options()
	if opts.Condition.(config.CgroupShell).Clock != first {
		t.Fatal("replaced a value receiver's explicit clock")
	}
}
