package config_test

import (
	"testing"

	"github.com/yohimik/kit/pkg/clock"
	"github.com/yohimik/kit/pkg/config"
)

func TestEndToEndOptionSnapshots(t *testing.T) {
	keys := []string{"port"}
	env := []string{"API_PORT=8080"}
	binding := config.NewEnvBinding(config.EnvBindingOptions{
		OverrideSettings: config.EnvBindingSettings{Keys: keys, Prefix: "API_"},
		Dependencies:     config.EnvBindingDependencies{Environ: env},
	})
	shell := config.NewShell(config.ShellOptions{OverrideSettings: config.ShellSettings{Env: env}})
	isolated := config.NewCgroupShell(config.CgroupShellOptions{Dependencies: config.CgroupShellDependencies{Shell: shell}})
	keys[0], env[0] = "changed", "API_PORT=0"
	if shell.OverrideSettings.Env[0] != "API_PORT=8080" {
		t.Fatal("shell kept the caller's environment slice")
	}
	shell.OverrideSettings.Env[0] = "API_PORT=1"
	if isolated.Dependencies.Shell.OverrideSettings.Env[0] != "API_PORT=8080" {
		t.Fatal("isolated shell shares its environment")
	}
	if config.NewShell(config.ShellOptions{}).OverrideSettings.Env != nil || config.NewShell(config.ShellOptions{OverrideSettings: config.ShellSettings{Env: []string{}}}).OverrideSettings.Env == nil {
		t.Fatal("lost the difference between inherited and empty environments")
	}
	values, _, err := config.NewLoader(config.Options{}).ReadSettings(t.Context(), "", config.Sources{Environment: binding})
	if err != nil || values["port"] != "8080" {
		t.Fatalf("bindings: %v, %v", values, err)
	}

	files := []string{"app.json"}
	tree := config.NewTree(config.TreeOptions{OverrideSettings: config.TreeSettings{Root: map[string]any{"server": values}, Files: files}})
	files[0], values["port"] = "changed", "0"
	if tree.Files[0] != "app.json" || tree.Root["server"].(map[string]any)["port"] != "8080" {
		t.Fatalf("tree shares input: %+v", tree)
	}
}

func TestEndToEndEmptyTreeOptions(t *testing.T) {
	omitted := config.NewTree(config.TreeOptions{})
	empty := config.NewTree(config.TreeOptions{OverrideSettings: config.TreeSettings{Root: map[string]any{}, Files: []string{}}})
	if omitted.Root != nil || omitted.Files != nil || empty.Root == nil || empty.Files == nil {
		t.Fatalf("omitted %#v, explicit empty %#v", omitted, empty)
	}
}

func TestEndToEndConditionClock(t *testing.T) {
	first := clock.NewMock(clock.MockOptions{})
	second := clock.NewMock(clock.MockOptions{})
	shared := config.NewCgroupShell(config.CgroupShellOptions{OverrideSettings: config.CgroupShellSettings{Parent: "worker"}})
	for _, source := range []clock.Clockx{first, second} {
		opts := config.NewLoader(config.Options{Dependencies: config.Dependencies{Clock: source, Condition: &shared}}).Options()
		bound := opts.Dependencies.Condition.(*config.CgroupShell)
		if bound.Dependencies.Clock != source || bound.OverrideSettings.Parent != shared.OverrideSettings.Parent || shared.Dependencies.Clock != nil {
			t.Fatal("a loader replaced another loader's clock")
		}
		opts = config.NewLoader(config.Options{Dependencies: config.Dependencies{Clock: source, Condition: shared}}).Options()
		if opts.Dependencies.Condition.(config.CgroupShell).Dependencies.Clock != source {
			t.Fatal("condition did not inherit the loader clock")
		}
	}
	shared.Dependencies.Clock = first
	opts := config.NewLoader(config.Options{Dependencies: config.Dependencies{Clock: second, Condition: &shared}}).Options()
	if opts.Dependencies.Condition != &shared || shared.Dependencies.Clock != first {
		t.Fatal("overrode an explicit condition clock")
	}
	opts = config.NewLoader(config.Options{Dependencies: config.Dependencies{Clock: second, Condition: shared}}).Options()
	if opts.Dependencies.Condition.(config.CgroupShell).Dependencies.Clock != first {
		t.Fatal("replaced a value receiver's explicit clock")
	}
}
