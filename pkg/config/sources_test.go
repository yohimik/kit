package config_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yohimik/kit/pkg/config"
)

func TestEndToEndConfiguredSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "worker.json")
	flags := config.Overrides{"enabled": false, "queues": []string{"fast"}}
	var loader config.Loaderx = config.NewLoader(config.Options{
		OverrideSettings: config.Settings{Path: path, Flags: flags},
		Dependencies: config.Dependencies{
			Environment: config.NewEnvBinding(config.EnvBindingOptions{
				OverrideSettings: config.EnvBindingSettings{Prefix: "WORKER_", Keys: []string{"name", "enabled"}},
			}),
		},
	})
	flags["enabled"] = true
	flags["queues"].([]string)[0] = "changed"
	opts := loader.Options()
	opts.OverrideSettings.Flags["queues"].([]string)[0] = "edited"
	delete(opts.OverrideSettings.Flags, "enabled")

	for _, name := range []string{"first", "second"} {
		t.Setenv("WORKER_NAME", name)
		t.Setenv("WORKER_ENABLED", "true")
		body := `{"name":"file","enabled":true,"file":"` + name + `"}`
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		tree, err := loader.LoadSettings(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if tree.Root["name"] != name || tree.Root["file"] != name || tree.Root["enabled"] != false ||
			!slices.Equal(tree.Files, []string{path}) || !slices.Equal(tree.Root["queues"].([]string), []string{"fast"}) {
			t.Fatalf("configured settings %+v", tree)
		}
		tree.Root["queues"].([]string)[0] = "edited"
	}

	values, files, err := loader.ReadSettings(t.Context(), "", config.Sources{Flags: config.Overrides{"port": 0}})
	if err != nil || len(files) != 0 || len(values) != 1 || values["port"] != 0 {
		t.Fatalf("per-call inputs inherited configured sources: %v, %v, %v", values, files, err)
	}
}

func TestEndToEndConfiguredSettingsErrors(t *testing.T) {
	loader := config.NewLoader(config.Options{
		OverrideSettings: config.Settings{Path: filepath.Join(t.TempDir(), "missing.json"), Flags: config.Overrides{"name": "partial"}},
	})
	if tree, err := loader.LoadSettings(t.Context()); !errors.Is(err, fs.ErrNotExist) || tree != nil {
		t.Fatalf("missing file: %+v, %v", tree, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if tree, err := loader.LoadSettings(ctx); !errors.Is(err, context.Canceled) || tree != nil {
		t.Fatalf("canceled load: %+v, %v", tree, err)
	}
}

func TestEndToEndEmptyConfiguredSettings(t *testing.T) {
	for _, loader := range []*config.Loader{nil, {}, config.NewLoader(config.Options{})} {
		tree, err := loader.LoadSettings(t.Context())
		if err != nil || tree.Root == nil || len(tree.Root) != 0 || tree.Files != nil || loader.Options().OverrideSettings.Flags != nil {
			t.Fatalf("empty settings: %+v, %v", tree, err)
		}
	}
	if config.NewLoader(config.Options{OverrideSettings: config.Settings{Flags: config.Overrides{}}}).Options().OverrideSettings.Flags == nil {
		t.Fatal("explicitly empty flags became nil")
	}
}
