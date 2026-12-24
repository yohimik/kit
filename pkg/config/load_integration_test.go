package config

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yohimik/kit/pkg/clock"
)

func TestEndToEndDiscoverWorkspace(t *testing.T) {
	dir := t.TempDir()
	const name = "workspace.json"
	project := filepath.Join(dir, "project")
	leaf := filepath.Join(project, "src")
	fallback := writeFile(t, fileFixture{dir: leaf, name: name, body: `{"name":"fallback"}`})
	// Restrict discovery to this workspace, independent of the host's ancestors.
	resolver := appResolver()
	resolver.Names = []string{name}
	resolver.Candidates = func(folder string) ([]string, error) {
		if folder != dir && folder != project && folder != leaf {
			return nil, nil
		}
		if _, err := os.Stat(filepath.Join(folder, name)); errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return []string{name}, nil
	}
	rec := newRecorder(LevelTrace)
	l := NewLoader(Options{Dependencies: Dependencies{Logger: rec}})
	discover := func(want string) {
		t.Helper()
		result, err := l.ResolveTree(t.Context(), leaf, resolver)
		if err != nil || result.Path != want || result.Root != filepath.Dir(want) || result.Tree == nil || !slices.Equal(result.Tree.Files, []string{want}) {
			t.Fatalf("discovered %+v, %v, want %s", result, err, want)
		}
	}
	discover(fallback)
	candidate := writeFile(t, fileFixture{dir: project, name: name, body: `{"hooks":[{"url":"local"}]}`})
	discover(candidate)
	root := writeFile(t, fileFixture{dir: dir, name: name, body: `{"areas":{"old":{"path":"elsewhere"}}}`})
	discover(candidate)
	writeFile(t, fileFixture{dir: dir, name: name, body: `{"areas":{"app":{"path":["missing","project"]}}}`})
	discover(root)
	resolver.Owns = nil
	discover(candidate)
	resolver.Classify = nil
	discover(fallback)
	var classes []string
	for _, entry := range rec.lines {
		if entry.event == EventResolveStep {
			classes = append(classes, entry.fields["class"].Text())
		}
	}
	if !slices.Contains(classes, "fallback") || !slices.Contains(classes, "candidate") || !slices.Contains(classes, "root") || !rec.isRecorded(EventResolveDone) {
		t.Fatalf("missing discovery diagnostics %v", classes)
	}
}

func TestEndToEndFolderOwnership(t *testing.T) {
	for _, tc := range []struct {
		areas string
		owned bool
	}{
		{`{"app":{"path":"project"}}`, true},
		{`{"app":{"path":["","project"]}}`, true},
		{`{"app":{"path":["project",1]}}`, false},
		{`{"app":{"path":false}}`, false},
		{`{"app":"project","missing":{}}`, false},
		{`["project"]`, false},
	} {
		dir := t.TempDir()
		root := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"areas":` + tc.areas + `}`})
		child := filepath.Join(dir, "project")
		local := writeFile(t, fileFixture{dir: child, name: "app.json", body: `{"hooks":[]}`})
		want := local
		if tc.owned {
			want = root
		}
		if got, _, err := resolve(t, child, appResolver()); err != nil || got != want {
			t.Errorf("%s selected %q, %v, want %q", tc.areas, got, err, want)
		}
	}
}

func TestEndToEndDiscoveryFailures(t *testing.T) {
	dir := t.TempDir()
	l := NewLoader(Options{})
	r := Resolver{Names: []string{"service.json"}, Candidates: func(string) ([]string, error) { return nil, nil }}
	if _, _, err := l.Resolve(t.Context(), dir, r); !errors.Is(err, ErrNoConfig) || !strings.Contains(err.Error(), dir) || !strings.Contains(err.Error(), "service.json") {
		t.Fatalf("missing config diagnostic: %v", err)
	}
	r.Candidates = func(string) ([]string, error) { return nil, os.ErrPermission }
	if _, _, err := l.Resolve(t.Context(), dir, r); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("candidate failure: %v", err)
	}
	writeFile(t, fileFixture{dir: dir, name: "service.json", body: `{"name":"local"}`})
	for _, stage := range []string{"before", "discovery", "read"} {
		ctx, cancel := context.WithCancel(t.Context())
		if stage == "before" {
			cancel()
		}
		r.Candidates = func(string) ([]string, error) {
			if stage == "discovery" {
				cancel()
			}
			return r.Names, nil
		}
		l := NewLoader(Options{
			Dependencies: Dependencies{
				ReadFile: func(path string) ([]byte, error) {
					if stage != "read" {
						t.Error("read after cancellation")
					}
					cancel()
					return os.ReadFile(path)
				},
			},
		})
		result, err := l.ResolveTree(ctx, dir, r)
		cancel()
		if !errors.Is(err, context.Canceled) || result.Path != "" || result.Tree != nil {
			t.Fatalf("%s: selected %+v, %v", stage, result, err)
		}
	}
}

func TestEndToEndReferenceGraph(t *testing.T) {
	dir := t.TempDir()
	first := writeFile(t, fileFixture{dir: dir, name: "hooks.json", body: `[{"url":"start","enabled":true}]`})
	writeFile(t, fileFixture{dir: dir, name: "tail.yaml", body: "- url: finish\n  retries: 3\n"})
	writeFile(t, fileFixture{dir: dir, name: "base.json", body: `{"name":"default","Flow":{"build":"test"}}`})
	writeFile(t, fileFixture{dir: dir, name: "tags.json", body: `["local","fast"]`})
	path := writeJSON(t, jsonFixture{dir: dir, name: "app.json", value: map[string]any{
		"$ref": "base.json", "NAME": "override",
		"hooks": map[string]any{"$ref": []string{first, "tail.yaml"}},
		"flow":  map[string]any{"build": map[string]any{"$ref": "tags.json"}},
	}})
	rec := newRecorder(LevelTrace)
	opts := Default()
	opts.Dependencies.Logger = rec
	l := NewLoader(opts)
	tree, err := l.ReadTree(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	clone := tree.Clone()
	clone.Root["hooks"].([]any)[0].(map[string]any)["enabled"] = false
	clone.Files[0] = "changed"
	var cfg appConfig
	if err := l.Decode(t.Context(), tree.Settings(l, nil), "", appFields(&cfg)); err != nil {
		t.Fatal(err)
	}
	if cfg.Name != "override" || cfg.Flow == nil || !slices.Equal(cfg.Flow.Build, []string{"local", "fast"}) || tree.Files[0] != path {
		t.Fatalf("merged config %+v, files %v", cfg, tree.Files)
	}
	if len(cfg.Hooks) != 2 || cfg.Hooks[0].URL != "start" || cfg.Hooks[1].Retries != 3 {
		t.Fatalf("wrong hook order: %+v", cfg.Hooks)
	}
	if cfg.Hooks[0].Enabled == nil || !*cfg.Hooks[0].Enabled {
		t.Fatal("changing the cloned hook also changed the original")
	}
	if !rec.isRecorded(EventRefMerge) || !rec.isRecorded(EventRefFollow) || !rec.isRecorded(EventDecodeDone) {
		t.Fatalf("incomplete trace %v", rec.events())
	}
	loaded, _ := rec.first(EventTreeLoaded)
	if loaded.fields["files"].Number() != 5 || loaded.fields["path"].Value() != path {
		t.Fatalf("wrong load summary %v", loaded)
	}
}

func TestEndToEndReferenceFailures(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"base.json": "{}", "list.json": "[]", "number.json": "1", "empty.toml": "", "empty.yaml": "",
		"cycle.json": `{"flow":{"$ref":"app.json"}}`, "deep.json": `{"build":{"$ref":"base.json"}}`,
		"bad.yaml": "[", "bad.toml": "a = [", "bad.json": "{",
	} {
		writeFile(t, fileFixture{dir: dir, name: name, body: body})
	}
	for _, tc := range []struct {
		ref, diagnostic string
		cause           error
	}{
		{`{"$ref":"cycle.json"}`, "cycle.json", ErrRefCycle},
		{`{"$ref":"deep.json"}`, "base.json", ErrRefDepth},
		{`{"$ref":"missing.json"}`, "missing.json", os.ErrNotExist},
		{`{"$ref":"empty.toml"}`, "empty", nil},
		{`{"$ref":"empty.yaml"}`, "empty", nil},
		{`{"$ref":[]}`, "at least one", nil},
		{`{"$ref":["base.json",false]}`, "[1]", nil},
		{`{"$ref":false}`, "$ref", ErrRefTarget},
		{`{"$ref":" "}`, "$ref", ErrRefTarget},
		{`{"$ref":"number.json","name":"x"}`, "single value", nil},
		{`{"$ref":["list.json","list.json"],"name":"x"}`, "list", nil},
		{`{"$ref":["base.json","list.json"]}`, "object", nil},
		{`{"$ref":["list.json","base.json"]}`, "list", nil},
		{`{"$ref":["number.json","base.json"]}`, "single value", nil},
		{`{"$ref":["base.json","missing.json"]}`, "missing.json", os.ErrNotExist},
		{`{"$ref":"base.json","nested":{"$ref":"bad.toml"}}`, "bad.toml", nil},
		{`[{"$ref":"bad.yaml"}]`, "jobs[0]", nil},
		{`{"$ref":"bad.json"}`, "bad.json", nil},
	} {
		path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"jobs":` + tc.ref + `}`})
		limit := DefaultMaxRefDepth
		if tc.cause == ErrRefDepth {
			limit = 1
		}
		l := NewLoader(Options{OverrideSettings: Settings{MaxRefDepth: limit}})
		values, files, err := l.ReadSettings(t.Context(), path, Sources{Flags: Overrides{"name": "fallback"}})
		if err == nil || values != nil || files != nil {
			t.Fatalf("%s: partial settings %v from %v, error %v", tc.ref, values, files, err)
		}
		if !strings.Contains(err.Error(), tc.diagnostic) || !strings.Contains(err.Error(), "app.json") || (tc.cause != nil && !errors.Is(err, tc.cause)) {
			t.Errorf("%s: values %v, files %v, error %v", tc.ref, values, files, err)
		}
	}
}

func TestEndToEndExportEnvironment(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "base.yaml", body: "HOST: localhost\nPORT: '80'\n"})
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"env":{"$ref":"base.yaml","PORT":"443"}}`})
	l := NewLoader(Options{})
	env, err := l.StringMapAt(t.Context(), path, []string{"Env"})
	if err != nil {
		t.Fatal(err)
	}
	merged := MergeEnv(env, map[string]string{"HOST": "example.com", "TOKEN": "a=b"})
	if err := ValidateEnv("child", merged, "APP_"); err != nil {
		t.Fatal(err)
	}
	if env["HOST"] != "localhost" || !slices.Equal(EnvPairs(merged), []string{"HOST=example.com", "PORT=443", "TOKEN=a=b"}) {
		t.Fatalf("input %v, child %v", env, merged)
	}
	missing, err := l.StringMapAt(t.Context(), path, []string{"absent"})
	if err != nil || EnvPairs(missing) != nil || !maps.Equal(MergeEnv(merged, missing), merged) {
		t.Fatalf("missing layer %v, %v", missing, err)
	}
	for _, key := range []string{"", "a=b", "a\x00b", "app_secret", "host"} {
		err := ValidateEnv("child", MergeEnv(merged, map[string]string{key: "secret-value"}), "APP_")
		if err == nil || strings.Contains(err.Error(), "secret-value") || (key == "host" && !errors.Is(err, ErrFoldCollision)) {
			t.Errorf("accepted invalid child key %q: %v", key, err)
		}
	}
	for _, body := range []string{`{"env":1}`, `{"env":{"PORT":443}}`, `{"env":{"$ref":"missing.json"}}`} {
		path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: body})
		if out, err := l.StringMapAt(t.Context(), path, []string{"env"}); err == nil || out != nil {
			t.Errorf("exported %s as %v", body, out)
		}
	}
}

func TestEndToEndBootstrapFromEmptyFile(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, fileFixture{dir: dir, name: "app.yaml", body: "# settings supplied at startup\n"})
	ctx := WithLogger(t.Context(), nil)
	l := NewLoader(Options{})
	sources := Sources{
		Environment: EnvBinding{
			OverrideSettings: EnvBindingSettings{Prefix: "APP_", Keys: []string{"name", "env.région"}},
			Dependencies:     EnvBindingDependencies{Environ: []string{"APP_NAME=worker", "APP_ENV_RÉGION=eu"}},
		},
		Flags: Overrides{"areas.libs.path": []string{"lib,a", "lib,b"}},
	}
	values, files, err := l.ReadSettings(ctx, path, sources)
	if err != nil || !slices.Equal(files, []string{path}) {
		t.Fatalf("bootstrap returned %v, %v", files, err)
	}
	var cfg appConfig
	if err := l.Decode(ctx, values, "", appFields(&cfg)); err != nil {
		t.Fatal(err)
	}
	if cfg.Name != "worker" || cfg.Env["région"] != "eu" || !slices.Equal(cfg.Areas["libs"].Path, []string{"lib,a", "lib,b"}) {
		t.Fatalf("bootstrap values %+v", cfg)
	}
	writeFile(t, fileFixture{dir: dir, name: "app.yaml", body: "- invalid root\n"})
	if got, files, err := l.ReadSettings(ctx, path, sources); err == nil || got != nil || files != nil || !strings.Contains(err.Error(), path) {
		t.Fatalf("invalid document accepted: %v, %v, %v", got, files, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if owner, keys, err := l.ResolveEdit(canceled, path, []string{"name"}); !errors.Is(err, context.Canceled) || owner != "" || keys != nil {
		t.Fatalf("canceled edit: %q, %q, %v", owner, keys, err)
	}
}

func TestEndToEndLoadDuration(t *testing.T) {
	source := clock.NewMock(clock.MockOptions{})
	rec := newRecorder(LevelDebug)
	loader := NewLoader(Options{
		Dependencies: Dependencies{
			Clock:  source,
			Logger: rec,
			ReadFile: func(string) ([]byte, error) {
				source.Advance(125 * time.Millisecond)
				return []byte("{}"), nil
			},
		},
	})
	if _, err := loader.ReadTree(t.Context(), "worker.json"); err != nil {
		t.Fatal(err)
	}
	loaded, isRecorded := rec.first(EventTreeLoaded)
	if !isRecorded || loaded.fields["duration"].Text() != "125ms" {
		t.Fatalf("load starting at the zero time: %+v", loaded)
	}
	for _, opts := range []Options{Default(), NewLoader(Options{}).Options()} {
		if _, isSystem := opts.Dependencies.Clock.(clock.System); !isSystem {
			t.Fatalf("unexpected default clock %T", opts.Dependencies.Clock)
		}
	}
}
