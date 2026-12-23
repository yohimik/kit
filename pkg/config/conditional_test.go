package config

import (
	"context"
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestEndToEndConditionalReferences(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		return writeFile(t, fileFixture{dir: dir, name: name, body: body})
	}
	base := write("shared/base.json", `{"name":"base","strict":true}`)
	live := write("shared/live.toml", "name = 'live'\n")
	local := write("shared/local.yaml", "name: local\n")
	empty := write("shared/empty.json", `{"name":"empty"}`)
	path := write("app.yaml", `$ref:
  env: KIT_STAGE
  cases:
    production: [shared/base.json, shared/live.toml]
    "": shared/empty.json
    ignored: missing.yaml
  default: shared/local.yaml
logLevel: info
`)
	var loader Loaderx = NewLoader(Options{})
	for _, tc := range []struct {
		value string
		isSet bool
		want  string
		files []string
	}{
		{"production", true, "live", []string{path, base, live}},
		{"", true, "empty", []string{path, empty}},
		{"", false, "local", []string{path, local}},
		{"PRODUCTION", true, "local", []string{path, local}},
	} {
		t.Setenv("KIT_STAGE", tc.value)
		if !tc.isSet {
			if err := os.Unsetenv("KIT_STAGE"); err != nil {
				t.Fatal(err)
			}
		}
		tree, err := loader.ReadTree(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		var rendered Treex = tree
		values := rendered.Settings(loader, nil)
		if values["name"] != tc.want || values["logLevel"] != "info" || !slices.Equal(tree.Files, tc.files) {
			t.Fatalf("got %v from %v, want %s from %v", values, tree.Files, tc.want, tc.files)
		}
		owner, key, err := loader.ResolveEdit(t.Context(), path, []string{"name"})
		if tc.want == "live" {
			if !errors.Is(err, ErrMultiRefEdit) {
				t.Fatalf("merged edit returned %v", err)
			}
		} else if err != nil || owner != tc.files[1] || !slices.Equal(key, []string{"name"}) {
			t.Fatalf("edit resolved to %q %v, %v", owner, key, err)
		}
		if file, _, err := loader.ResolveEdit(t.Context(), path, []string{"logLevel"}); err != nil || file != path {
			t.Fatalf("local edit resolved to %q, %v", file, err)
		}
	}
}

func TestEndToEndConditionalRefListAndEdit(t *testing.T) {
	dir := t.TempDir()
	base := writeFile(t, fileFixture{dir: dir, name: "base.json", body: `{"name":"base"}`})
	chosen := writeFile(t, fileFixture{dir: dir, name: "chosen.json", body: `{"name":"chosen"}`})
	path := writeFile(t, fileFixture{dir: dir, name: "app.toml", body: `"$include" = ["base.json", {env = "STAGE", cases = {prod = "chosen.json"}}]`})
	loader := NewLoader(Options{RefKey: "$include", LookupEnv: func(name string) (string, bool) { return "prod", name == "STAGE" }})
	tree, err := loader.ReadTree(t.Context(), path)
	if err != nil || tree.Root["name"] != "chosen" || !slices.Equal(tree.Files, []string{path, base, chosen}) {
		t.Fatalf("unexpected selection %v, %v", tree, err)
	}
	nested := writeFile(t, fileFixture{dir: dir, name: "nested.json", body: `{"app":{"$include":{"env":"STAGE","cases":{"prod":"chosen.json","other":"base.json"}}}}`})
	file, key, err := loader.ResolveEdit(t.Context(), nested, []string{"app", "name"})
	if err != nil || file != chosen {
		t.Fatalf("resolved to %s, %v", file, err)
	}
	if err := ApplyEdits(t.Context(), file, []Edit{{KeyPath: key, Value: "new"}}); err != nil {
		t.Fatal(err)
	}
	values, err := loader.StringMapAt(t.Context(), nested, []string{"app"})
	if err != nil || values["name"] != "new" {
		t.Fatalf("edit missing %v, %v", values, err)
	}
}

func TestEndToEndInvalidConditionalRefs(t *testing.T) {
	const secret = "private-unmatched-value"
	loader := NewLoader(Options{LookupEnv: func(string) (string, bool) { return secret, true }})
	dir := t.TempDir()
	for _, raw := range []string{
		`{}`,
		`{"env":"a=b","cases":{"dev":"dev.json"}}`,
		`{"env":"STAGE","cases":{}}`,
		`{"env":"STAGE","cases":{"dev":false}}`,
		`{"env":"STAGE","cases":{"dev":"dev.json"},"other":"bad"}`,
		`{"env":"STAGE","cases":{"dev":["dev.json"," "]}}`,
		`{"env":"STAGE","cases":{"dev":"dev.json"},"default":[]}`,
		`[{"env":"STAGE","cases":{"dev":"dev.json"}}]`,
	} {
		path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"app":{"$ref":` + raw + `}}`})
		_, err := loader.ReadTree(t.Context(), path)
		var key *KeyError
		if !errors.Is(err, ErrRefTarget) || !errors.As(err, &key) || key.Key != "app" || strings.Contains(err.Error(), secret) {
			t.Fatalf("invalid selector %s produced %v", raw, err)
		}
	}
	path := writeFile(t, fileFixture{dir: dir, name: "loop.json", body: `{"$ref":{"env":"STAGE","cases":{"dev":"missing.json"},"default":"loop.json"}}`})
	if _, err := loader.ReadTree(t.Context(), path); !errors.Is(err, ErrRefCycle) {
		t.Fatalf("cycle returned %v", err)
	}
}

type testOptions struct{}

func (testOptions) Options() Options { return Options{KeyDelim: "/"} }

func TestEndToEndLayeredSettings(t *testing.T) {
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.json", body: `{"enabled":true,"Name":"file","server":{"port":80,"host":"file"},"tags":["file"]}`})
	var loader SettingsReaderx = NewLoader(Options{})
	env := EnvBinding{Prefix: "APP_", Keys: []string{"name", "server.port", "server.host", "enabled"}, Environ: []string{"APP_NAME=env", "APP_SERVER_PORT=81", "APP_ENABLED=false"}}
	flags := Overrides{"Name": "", "server.port": 0, "tags": []string{}}
	for _, tc := range []struct {
		path    string
		sources Sources
		want    map[string]any
	}{
		{path, Sources{}, map[string]any{"enabled": true, "Name": "file", "server": map[string]any{"port": float64(80), "host": "file"}, "tags": []any{"file"}}},
		{path, Sources{Environment: env}, map[string]any{"enabled": "false", "name": "env", "server": map[string]any{"port": "81", "host": "file"}, "tags": []any{"file"}}},
		{path, Sources{Environment: env, Flags: flags}, map[string]any{"enabled": "false", "Name": "", "server": map[string]any{"port": 0, "host": "file"}, "tags": []string{}}},
		{"", Sources{Flags: Overrides{"enabled": false}}, map[string]any{"enabled": false}},
		{"", Sources{Environment: env, Flags: Overrides{"server": "flag"}}, map[string]any{"enabled": "false", "name": "env", "server": "flag"}},
	} {
		got, files, err := loader.ReadSettings(t.Context(), tc.path, tc.sources)
		if err != nil || !reflect.DeepEqual(got, tc.want) || (tc.path != "" && !slices.Equal(files, []string{path})) || (tc.path == "" && files != nil) {
			t.Fatalf("got %v from %v, %v, want %v", got, files, err, tc.want)
		}
	}
	tree := Tree{Root: map[string]any{"db/port": 80}}
	if got := tree.Settings(testOptions{}, nil); !reflect.DeepEqual(got, map[string]any{"db": map[string]any{"port": 80}}) {
		t.Fatalf("ignored injected options %v", got)
	}
}

type cancelBinding struct{ cancel context.CancelFunc }

func (b cancelBinding) Overrides(context.Context) (Overrides, error) {
	b.cancel()
	return Overrides{"unexpected": "partial"}, nil
}

func TestEndToEndLayerFailures(t *testing.T) {
	loader := NewLoader(Options{Logger: Nop()})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	for _, tc := range []struct {
		path  string
		env   EnvBindingx
		cause error
	}{
		{"missing-file.json", nil, os.ErrNotExist},
		{"", EnvBinding{Strict: true, Environ: []string{"UNBOUND=secret"}}, nil},
		{"", cancelBinding{cancel}, context.Canceled},
		{"", nil, context.Canceled},
	} {
		settings, files, err := loader.ReadSettings(ctx, tc.path, Sources{Environment: tc.env, Flags: Overrides{"enabled": true}})
		if err == nil || settings != nil || files != nil || (tc.cause != nil && !errors.Is(err, tc.cause)) || strings.Contains(err.Error(), "secret") {
			t.Fatalf("got partial result %v, %v or unexpected error %v", settings, files, err)
		}
	}
}
