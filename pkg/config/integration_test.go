package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
)

// loadFrom is the whole story in one call: find the file from dir, read it,
// render the settings, decode.
func loadFrom(t *testing.T, dir string, ov Overrides) (*appConfig, *Tree, string, error) {
	t.Helper()
	l := NewLoader(Options{})
	path, _, err := l.Resolve(t.Context(), dir, appResolver())
	if err != nil {
		return nil, nil, "", err
	}
	cfg, tree, err := loadApp(t, path, ov)
	return cfg, tree, path, err
}

func TestEndToEndAcrossFormatsAndFolders(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "cfg/areas.yaml", body: strings.Join([]string{
		"libs:",
		"  path: pkgs",
		"  flow:",
		"    $ref: ./flow.toml",
		"  env:",
		"    $ref: [../base.json, ./libs.yaml]",
		"apps:",
		"  path: [apps, extra]",
		"  versioning: fixed",
		"",
	}, "\n")})
	writeFile(t, fileFixture{dir: dir, name: "cfg/flow.toml", body: "build = [\"compile\", \"link\"]\n"})
	writeFile(t, fileFixture{dir: dir, name: "cfg/libs.yaml", body: "MiXed: local\nOnly: libs\n"})
	writeFile(t, fileFixture{dir: dir, name: "base.json", body: `{"MIXED": "base", "Shared": "base"}`})
	writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{
		"name": "monorepo",
		"areas": {"$ref": "./cfg/areas.yaml"},
		"custom": {"team": "platform"}
	}`})
	deep := filepath.Join(dir, "pkgs", "core", "src")
	if err := os.MkdirAll(deep, fixtureDirectoryMode); err != nil {
		t.Fatal(err)
	}

	cfg, tree, path, err := loadFrom(t, deep, nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if path != filepath.Join(dir, "app.json") {
		t.Errorf("resolved %q", path)
	}
	if cfg.Name != "monorepo" {
		t.Errorf("name = %q", cfg.Name)
	}
	libs := cfg.Areas["libs"]
	if want := []string{"compile", "link"}; !reflect.DeepEqual(want, libs.Flow.Build) {
		t.Errorf("build = %#v", libs.Flow.Build)
	}
	wantEnv := map[string]string{"MiXed": "local", "Shared": "base", "Only": "libs"}
	if !reflect.DeepEqual(wantEnv, libs.Env) {
		t.Errorf("env = %#v, want %#v", libs.Env, wantEnv)
	}
	if want := []string{"apps", "extra"}; !reflect.DeepEqual(want, cfg.Areas["apps"].Path) {
		t.Errorf("path = %#v", cfg.Areas["apps"].Path)
	}
	// Keys are visited in order at every level, so the files come back in the
	// order the walk read them: `env` before `flow` inside `libs`.
	wantFiles := []string{
		path,
		filepath.Join(dir, "cfg", "areas.yaml"),
		filepath.Join(dir, "base.json"),
		filepath.Join(dir, "cfg", "libs.yaml"),
		filepath.Join(dir, "cfg", "flow.toml"),
	}
	if !reflect.DeepEqual(wantFiles, tree.Files) {
		t.Errorf("files = %#v, want %#v", tree.Files, wantFiles)
	}
}

func TestEndToEndThreeLevelFanOut(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "shared/flow.json", body: `{"build": ["b"], "publish": ["p"]}`})
	for _, name := range []string{"one", "two"} {
		writeFile(t, fileFixture{dir: dir, name: "areas/" + name + "/area.json",
			body: `{"path": "` + name + `", "flow": {"$ref": "../../shared/flow.json"}}`})
		writeFile(t, fileFixture{dir: dir, name: "areas/" + name + ".json",
			body: `{"` + name + `": {"$ref": "./` + name + `/area.json"}}`})
	}
	path := writeFile(t, fileFixture{dir: dir, name: "app.json",
		body: `{"areas": {"$ref": ["./areas/one.json", "./areas/two.json"]}}`})

	cfg, tree, err := loadApp(t, path, nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	for _, name := range []string{"one", "two"} {
		area := cfg.Areas[name]
		if !reflect.DeepEqual([]string{name}, area.Path) {
			t.Errorf("%s path = %#v", name, area.Path)
		}
		if area.Flow == nil || !reflect.DeepEqual([]string{"b"}, area.Flow.Build) {
			t.Errorf("%s flow = %#v", name, area.Flow)
		}
	}
	if len(tree.Files) != 7 {
		t.Errorf("files = %#v, want the shared leaf read once per branch", tree.Files)
	}
}

func TestEndToEndOverridesLandOnTheDecodedModel(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "areas.json", body: `{"libs": {"Path": "pkgs", "versioning": "fixed"}}`})
	path := writeFile(t, fileFixture{dir: dir, name: "app.json",
		body: `{"LogLevel": "debug", "areas": {"$ref": "./areas.json"}}`})

	cfg, _, err := loadApp(t, path, Overrides{
		"logLevel":              "warn",
		"areas.libs.path":       "elsewhere",
		"areas.libs.flow.build": []string{"one"},
	})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.LogLevel != "warn" {
		t.Errorf("logLevel = %q", cfg.LogLevel)
	}
	libs := cfg.Areas["libs"]
	if !reflect.DeepEqual([]string{"elsewhere"}, libs.Path) {
		t.Errorf("path = %#v", libs.Path)
	}
	if libs.Versioning != "fixed" {
		t.Errorf("everything the override did not name survives: %q", libs.Versioning)
	}
	if libs.Flow == nil || !reflect.DeepEqual([]string{"one"}, libs.Flow.Build) {
		t.Errorf("flow = %#v", libs.Flow)
	}
}

func TestEndToEndEditGoesWhereTheKeyIsWritten(t *testing.T) {
	dir := t.TempDir()
	inner := writeFile(t, fileFixture{dir: dir, name: "areas.json", body: "{\n  \"libs\": {\n    \"path\": [\"old\"]\n  }\n}\n"})
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"name": "app", "areas": {"$ref": "./areas.json"}}`})
	l := NewLoader(Options{})

	file, keyPath, err := l.ResolveEdit(t.Context(), path, []string{"areas", "libs", "path"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if file != inner {
		t.Fatalf("file = %q, want %q", file, inner)
	}
	if err := ApplyEdits(t.Context(), file, []Edit{{KeyPath: keyPath, Value: []string{"new"}}}); err != nil {
		t.Fatalf("apply: %v", err)
	}

	cfg, _, err := loadApp(t, path, nil)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if !reflect.DeepEqual([]string{"new"}, cfg.Areas["libs"].Path) {
		t.Errorf("path = %#v", cfg.Areas["libs"].Path)
	}
	if got := readBack(t, path); !strings.Contains(got, `"$ref": "./areas.json"`) {
		t.Errorf("the reference did not survive the write:\n%s", got)
	}
}

func TestEndToEndZeroLoader(t *testing.T) {
	var loader Loader
	if opts := loader.Options(); opts.Dependencies.ReadFile == nil || opts.OverrideSettings.KeyDelim != DefaultKeyDelim {
		t.Fatal("zero loader did not initialize the reader and key delimiter")
	}
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.json", body: `{"server.port":80}`})
	tree, err := loader.ReadTree(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	server := tree.Settings(&loader, Overrides{"server.host": "localhost"})["server"].(map[string]any)
	if server["port"] != float64(80) || server["host"] != "localhost" {
		t.Fatalf("unexpected settings %v", server)
	}
}

func TestEndToEndInvalidParser(t *testing.T) {
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.cfg", body: "{}"})
	loader := NewLoader(Options{Dependencies: Dependencies{Formats: map[string]Unmarshal{".cfg": nil}}})
	if _, err := loader.ReadTree(t.Context(), path); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("nil parser returned %v", err)
	}
}

func TestEndToEndNestedOverrideIsolation(t *testing.T) {
	tree := &Tree{}
	parent := map[string]any{"tls": map[string]any{"enabled": false}}
	overrides := Overrides{"server": parent, "server.tls.enabled": true}
	got := tree.Settings(nil, overrides)["server"].(map[string]any)
	if got["tls"].(map[string]any)["enabled"] != true || parent["tls"].(map[string]any)["enabled"] != false {
		t.Fatalf("overrides changed input: %v, output: %v", parent, got)
	}
	var empty map[string]any
	if tree.Settings(nil, Overrides{"server": empty, "server.port": 80})["server"].(map[string]any)["port"] != 80 {
		t.Fatal("missing port under nil parent")
	}
}

func TestEndToEndRejectIntegerOverflow(t *testing.T) {
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.json", body: `{"ports":[80,1e30]}`})
	tree, err := readTree(t, path)
	if err != nil {
		t.Fatal(err)
	}
	ports := []int{443}
	err = DecodeObject(tree.Settings(nil, nil), "", Fields{"ports": Ints(&ports)})
	if err == nil || !strings.Contains(err.Error(), "ports[1]") || !reflect.DeepEqual(ports, []int{443}) {
		t.Fatalf("overflow returned ports %v, error %v", ports, err)
	}
}

func TestEndToEndEditOwnership(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "defaults.json", body: `{"size":4}`})
	inner := writeFile(t, fileFixture{dir: dir, name: "inner.json", body: `{"count":1}`})
	outer := writeFile(t, fileFixture{dir: dir, name: "outer.json", body: `{"$ref":"defaults.json","workers":{"$ref":"inner.json"}}`})
	root := writeFile(t, fileFixture{dir: dir, name: "root.json", body: `{"$ref":"outer.json"}`})
	for _, path := range []string{root, outer} {
		file, keys, err := resolveEdit(t, path, []string{"workers", "count"})
		if err != nil || file != inner || !reflect.DeepEqual(keys, []string{"count"}) {
			t.Fatalf("resolved %s to %s %v, error %v", path, file, keys, err)
		}
	}
	file, keys, err := resolveEdit(t, root, []string{"size"})
	if err != nil || filepath.Base(file) != "defaults.json" || !reflect.DeepEqual(keys, []string{"size"}) {
		t.Fatalf("root reference resolved to %s %v, error %v", file, keys, err)
	}
	if _, _, err := resolveEdit(t, outer, nil); !errors.Is(err, ErrRefEdit) {
		t.Fatalf("composed document returned %v", err)
	}
}

func TestEndToEndStaleEdit(t *testing.T) {
	for _, action := range []string{"replace", "delete"} {
		t.Run(action, func(t *testing.T) {
			path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.json", body: `{"count":1}`})
			p, err := PrepareEdits(t.Context(), PrepareOptions{OverrideSettings: PrepareSettings{Path: path, Edits: []Edit{{KeyPath: []string{"count"}, Value: 2}}}})
			if err != nil {
				t.Fatal(err)
			}
			const updated = `{"count":3}`
			if action == "delete" {
				err = os.Remove(path)
			} else {
				err = os.WriteFile(path, []byte(updated), privateFixtureMode)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := p.Commit(); err == nil {
				t.Fatal("stale edit committed")
			}
			if _, err := os.Stat(path + BackupSuffix); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("stale commit changed backup: %v", err)
			}
			if action == "replace" && readBack(t, path) != updated {
				t.Fatal("new contents lost")
			}
		})
	}
}

// renderingAdapter forwards events as text, as an adapter for a logger with
// a single sink would.
type renderingAdapter struct {
	mu    sync.Mutex
	lines []string
}

func (*renderingAdapter) Enabled(Level) bool { return true }

func (a *renderingAdapter) Log(level Level, event string, fields ...Field) {
	line := level.String() + " " + event
	for _, field := range fields {
		line += fmt.Sprintf(" %s=%v", field.Key, field.Value())
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.lines = append(a.lines, line)
}

func (a *renderingAdapter) isLogged(prefix string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.ContainsFunc(a.lines, func(line string) bool { return strings.HasPrefix(line, prefix) })
}

func TestEndToEndLoggingAdapter(t *testing.T) {
	adapter := &renderingAdapter{}
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.json", body: `{"name":"app","strict":"invalid"}`})
	l := NewLoader(Options{
		OverrideSettings: Settings{Path: path},
		Dependencies: Dependencies{
			Logger: adapter,
			Environment: EnvBinding{
				OverrideSettings: EnvBindingSettings{Prefix: "APP_", Keys: []string{"name"}},
				Dependencies:     EnvBindingDependencies{Environ: []string{"APP_NAME=env", "APP_UNKNOWN=private"}},
			},
		},
	})
	tree, err := l.LoadSettings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var cfg appConfig
	if err := l.Decode(t.Context(), tree.Root, "", appFields(&cfg)); err == nil {
		t.Fatal("invalid strict value decoded")
	}
	if err := ApplyEdits(WithLogger(t.Context(), adapter), path, []Edit{{KeyPath: []string{"strict"}, Value: true}}); err != nil {
		t.Fatal(err)
	}
	adapter.Log(LevelError, "adapter.custom", Any("ports", []int{80}))
	for _, prefix := range []string{
		"trace " + EventFileRead + " path=" + path,
		"warn " + EventEnvUnmatched + " var=APP_UNKNOWN",
		"debug " + EventDecodeFailed + " at=the document error=strict: wants",
		"debug " + EventEditPrepared + " path=" + path + " edits=1 changed=true",
		"info " + EventEditCommitted,
		"error adapter.custom ports=[80]",
	} {
		if !adapter.isLogged(prefix) {
			t.Errorf("missing %q in %q", prefix, adapter.lines)
		}
	}
	if name := Level(LevelError + 1).String(); name != "level(5)" {
		t.Errorf("unknown level named %q", name)
	}
	var missing *Tree
	if missing.Clone() != nil || tree.Clone().Root["name"] != "env" {
		t.Error("clone of a missing or loaded tree")
	}
}
