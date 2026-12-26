package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const unsupportedInputErrorMessage = "this program reads json and yaml config files"

func TestReadTreeFormats(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct{ name, body string }{
		{"app.json", `{"env": {"MiXed": "v"}}`},
		{"app.yaml", "env:\n  MiXed: v\n"},
		{"app.yml", "env:\n  MiXed: v\n"},
		{"app.toml", "[env]\nMiXed = \"v\"\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree, err := readTree(t, writeFile(t, fileFixture{dir: dir, name: tc.name, body: tc.body}))
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			want := map[string]any{"env": map[string]any{"MiXed": "v"}}
			if !reflect.DeepEqual(want, tree.Root) {
				t.Errorf("root = %#v, want %#v", tree.Root, want)
			}
		})
	}
}

func TestReadTreeExtensionIsMatchedCaseInsensitively(t *testing.T) {
	tree, err := readTree(t, writeFile(t, fileFixture{dir: t.TempDir(), name: "APP.JSON", body: `{"name": "v"}`}))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if tree.Root["name"] != "v" {
		t.Errorf("root = %#v", tree.Root)
	}
}

func TestReadTreeUnknownFormatIsRefused(t *testing.T) {
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.ini", body: "[env]\nMiXed = v\n"})

	_, err := readTree(t, path)
	if !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("err = %v, want ErrUnsupportedFormat", err)
	}
	var fe *FileError
	if !errors.As(err, &fe) || fe.Path() != path {
		t.Fatalf("err = %v, want a *FileError naming %s", err, path)
	}
	if want := "cannot read " + path; !strings.Contains(err.Error(), want) {
		t.Errorf("err = %q, want it to contain %q", err, want)
	}
}

func TestReadTreeFallbackFormatClaimsTheRest(t *testing.T) {
	dir := t.TempDir()
	cause := errors.New(unsupportedInputErrorMessage)
	formats := DefaultFormats()
	formats[""] = func([]byte) (any, error) { return nil, cause }
	l := NewLoader(Options{Dependencies: Dependencies{Formats: formats}})

	_, err := l.ReadTree(t.Context(), writeFile(t, fileFixture{dir: dir, name: "app.ini", body: "x = 1\n"}))
	if !errors.Is(err, cause) {
		t.Fatalf("err = %v, want the caller's own error", err)
	}
	if errors.Is(err, ErrUnsupportedFormat) {
		t.Error("the fallback took the file, so the library's own sentinel has no business here")
	}
	// The claimed extensions still go to their own parsers.
	tree, err := l.ReadTree(t.Context(), writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"name": "v"}`}))
	if err != nil || tree.Root["name"] != "v" {
		t.Fatalf("tree = %#v, err = %v", tree, err)
	}
}

func TestReadTreeReadFileIsTheOneDoor(t *testing.T) {
	files := map[string]string{
		"/virtual/app.json":  `{"flow": {"$ref": "./flow.json"}}`,
		"/virtual/flow.json": `{"build": ["one"]}`,
	}
	var read []string
	l := NewLoader(Options{
		Dependencies: Dependencies{
			ReadFile: func(path string) ([]byte, error) {
				read = append(read, path)
				body, ok := files[filepath.ToSlash(path)]
				if !ok {
					return nil, os.ErrNotExist
				}
				return []byte(body), nil
			},
		},
	})

	tree, err := l.ReadTree(t.Context(), "/virtual/app.json")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	want := map[string]any{"flow": map[string]any{"build": []any{"one"}}}
	if !reflect.DeepEqual(want, tree.Root) {
		t.Errorf("root = %#v, want %#v", tree.Root, want)
	}
	if len(read) != 2 {
		t.Errorf("read %v, want both files through the hook", read)
	}
}

func TestReadTreeMalformedFileIsReported(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"app.json", "{not json"},
		{"app.yaml", "a:\n b: [\n"},
		{"app.toml", "a = = 1\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeFile(t, fileFixture{dir: t.TempDir(), name: tc.name, body: tc.body})
			_, err := readTree(t, path)
			if err == nil {
				t.Fatal("want an error")
			}
			if want := "cannot read " + path; !strings.Contains(err.Error(), want) {
				t.Errorf("err = %q, want it to contain %q", err, want)
			}
		})
	}
}

func TestReadTreeMissingFileIsReported(t *testing.T) {
	path := filepath.Join(t.TempDir(), "absent.json")
	_, err := readTree(t, path)
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v, want it to unwrap to os.ErrNotExist", err)
	}
}

func TestReadTreeEmptyFileIsAnEmptyObject(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"app.yaml", ""},
		{"app.json", "null"},
		{"app.toml", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree, err := readTree(t, writeFile(t, fileFixture{dir: t.TempDir(), name: tc.name, body: tc.body}))
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			if len(tree.Root) != 0 {
				t.Errorf("root = %#v, want empty", tree.Root)
			}
		})
	}
}

func TestReadTreeTopLevelMustBeAnObject(t *testing.T) {
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.yaml", body: "- one\n- two\n"})

	_, err := readTree(t, path)
	if err == nil || !strings.Contains(err.Error(), "the top level is not an object") {
		t.Fatalf("err = %v", err)
	}
}

func TestReadTreeRenamesNothing(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{
		"Areas": {"Libs": {
			"Env": {"MiXed": "v"},
			"Areas": {"Inner": {"Path": "p"}}
		}},
		"Hooks": [{"URL": "u"}]
	}`})

	tree, err := readTree(t, path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	want := map[string]any{
		"Areas": map[string]any{"Libs": map[string]any{
			"Env":   map[string]any{"MiXed": "v"},
			"Areas": map[string]any{"Inner": map[string]any{"Path": "p"}},
		}},
		"Hooks": []any{map[string]any{"URL": "u"}},
	}
	if !reflect.DeepEqual(want, tree.Root) {
		t.Errorf("root = %#v, want %#v", tree.Root, want)
	}
}

func TestReadTreeConvertsGenericMaps(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "inner.json", body: `{"deep": "v"}`})
	path := writeFile(t, fileFixture{dir: dir, name: "app.yaml", body: strings.Join([]string{
		"generic:",
		"  MiXed: v",
		"  1: one",
		"  true: yes",
		"  3.5: fraction",
		"nestedref:",
		"  2:",
		"    $ref: ./inner.json",
		"",
	}, "\n")})

	tree, err := readTree(t, path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	generic, _ := tree.Root["generic"].(map[string]any)
	want := map[string]any{"MiXed": "v", "1": "one", "true": "yes", "3.5": "fraction"}
	if !reflect.DeepEqual(want, generic) {
		t.Errorf("generic = %#v, want %#v", generic, want)
	}
	wantRef := map[string]any{"2": map[string]any{"deep": "v"}}
	if !reflect.DeepEqual(wantRef, tree.Root["nestedref"]) {
		t.Errorf("nestedref = %#v, want %#v", tree.Root["nestedref"], wantRef)
	}
}

func TestStringKeyedSettlesCollisionsTheSameWay(t *testing.T) {
	in := map[any]any{1: "number", "1": "text", "keep": "kept"}
	first := normalizeKeys(in)
	if first["keep"] != "kept" {
		t.Errorf("converted = %#v", first)
	}
	for i := 0; i < 50; i++ {
		if got := normalizeKeys(in)["1"]; got != first["1"] {
			t.Fatalf("run %d gave %#v where the first gave %#v", i, got, first["1"])
		}
	}
}

func TestReadTreeGenericRootIsAnObject(t *testing.T) {
	tree, err := readTree(t, writeFile(t, fileFixture{dir: t.TempDir(), name: "app.yaml", body: "1: one\ntwo: 2\n"}))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	want := map[string]any{"1": "one", "two": 2}
	if !reflect.DeepEqual(want, tree.Root) {
		t.Errorf("root = %#v, want %#v", tree.Root, want)
	}
}

// Rendering settings leaves the parsed tree intact.
func TestSettingsLeaveParsedTreeIntact(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"env": {"MiXed": "v"}, "flow": {"build": ["one"]}}`})

	tree, err := readTree(t, path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	out := tree.Settings(nil, Overrides{"logLevel": "warn"})
	out["env"].(map[string]any)["MiXed"] = "changed"
	if got := tree.Root["env"].(map[string]any)["MiXed"]; got != "v" {
		t.Errorf("the tree was written through: %q", got)
	}
	if _, added := tree.Root["logLevel"]; added {
		t.Error("the overrides reached the tree")
	}
}

func TestRefReplacesTheValue(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "areas.json", body: `{"libs": {"path": "pkgs", "flow": {"$ref": "./flow.yaml"}}}`})
	writeFile(t, fileFixture{dir: dir, name: "flow.yaml", body: "build:\n  - build\n"})
	writeFile(t, fileFixture{dir: dir, name: "shell.json", body: `["/bin/bash", "-c"]`})
	writeFile(t, fileFixture{dir: dir, name: "name.yaml", body: "'the-name'\n"})
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{
		"areas": {"$ref": "./areas.json"},
		"shell": {"$ref": "./shell.json"},
		"name": {"$ref": "./name.yaml"}
	}`})

	cfg, tree, err := loadApp(t, path, nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got := cfg.Areas["libs"].Path; !reflect.DeepEqual([]string{"pkgs"}, got) {
		t.Errorf("path = %#v", got)
	}
	if got := cfg.Areas["libs"].Flow.Build; !reflect.DeepEqual([]string{"build"}, got) {
		t.Errorf("an object through two files: %#v", got)
	}
	if !reflect.DeepEqual([]string{"/bin/bash", "-c"}, cfg.Shell) {
		t.Errorf("a referenced list: %#v", cfg.Shell)
	}
	if cfg.Name != "the-name" {
		t.Errorf("a referenced single value: %q", cfg.Name)
	}
	want := []string{
		path,
		filepath.Join(dir, "areas.json"),
		filepath.Join(dir, "flow.yaml"),
		filepath.Join(dir, "name.yaml"),
		filepath.Join(dir, "shell.json"),
	}
	if !reflect.DeepEqual(want, tree.Files) {
		t.Errorf("files = %#v, want %#v", tree.Files, want)
	}
}

func TestRefLoadsTheSameConfigurationAsInline(t *testing.T) {
	whole := appConfig{
		Name:  "app",
		Env:   map[string]string{"MiXed": "v"},
		Areas: map[string]areaConfig{"libs": {Path: []string{"pkgs"}}},
	}
	inlineDir := t.TempDir()
	inline, _, err := loadApp(t, writeJSON(t, jsonFixture{dir: inlineDir, name: "app.json", value: whole}), nil)
	if err != nil {
		t.Fatalf("inline: %v", err)
	}

	dir := t.TempDir()
	writeJSON(t, jsonFixture{dir: dir, name: "areas.json", value: whole.Areas})
	writeFile(t, fileFixture{dir: dir, name: "env.yaml", body: "MiXed: v\n"})
	split := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{
		"name": "app",
		"areas": {"$ref": "./areas.json"},
		"env": {"$ref": "./env.yaml"}
	}`})

	loaded, _, err := loadApp(t, split, nil)
	if err != nil {
		t.Fatalf("split: %v", err)
	}
	if !reflect.DeepEqual(inline, loaded) {
		t.Errorf("split = %#v, want the inline %#v", loaded, inline)
	}
}

func TestRefResolvesAgainstTheFileThatWroteIt(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "flow.yaml", body: "build:\n  - wrong\n"})
	writeFile(t, fileFixture{dir: dir, name: "cfg/flow.yaml", body: "build:\n  - right\n"})
	writeFile(t, fileFixture{dir: dir, name: "cfg/areas.json", body: `{"libs": {"path": "pkgs", "flow": {"$ref": "./flow.yaml"}}}`})
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"areas": {"$ref": "./cfg/areas.json"}}`})

	cfg, _, err := loadApp(t, path, nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got := cfg.Areas["libs"].Flow.Build; !reflect.DeepEqual([]string{"right"}, got) {
		t.Errorf("build = %#v", got)
	}
}

func TestRefAbsolutePath(t *testing.T) {
	shared := writeFile(t, fileFixture{dir: t.TempDir(), name: "flow.json", body: `{"build": ["shared"]}`})
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.json",
		body: `{"flow": {"$ref": "` + filepath.ToSlash(shared) + `"}}`})

	cfg, _, err := loadApp(t, path, nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got := cfg.Flow.Build; !reflect.DeepEqual([]string{"shared"}, got) {
		t.Errorf("build = %#v", got)
	}
}

func TestRefSiblingKeysOverride(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "area.yaml", body: "path: pkgs\nversioning: fixed\n"})
	writeFile(t, fileFixture{dir: dir, name: "independent.json", body: `"independent"`})
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{
		"areas": {
			"libs": {"$ref": "./area.yaml"},
			"apps": {"$ref": "./area.yaml", "Versioning": {"$ref": "./independent.json"}}
		}
	}`})

	cfg, _, err := loadApp(t, path, nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got := cfg.Areas["libs"].Versioning; got != "fixed" {
		t.Errorf("the fragment as it is: %q", got)
	}
	if got := cfg.Areas["apps"].Versioning; got != "independent" {
		t.Errorf("the sibling wins, however the two files spell the key: %q", got)
	}
	if got := cfg.Areas["apps"].Path; !reflect.DeepEqual([]string{"pkgs"}, got) {
		t.Errorf("everything it did not override survives: %#v", got)
	}
}

func TestRefSiblingDecidesTheEntrySpelling(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "env.json", body: `{"build": "fragment", "test": "kept"}`})
	writeFile(t, fileFixture{dir: dir, name: "more.json", body: `{"Test": "later"}`})
	path := writeFile(t, fileFixture{dir: dir, name: "app.json",
		body: `{"env": {"$ref": ["./env.json", "./more.json"], "Build": "sibling"}}`})

	cfg, _, err := loadApp(t, path, nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	want := map[string]string{"Build": "sibling", "Test": "later"}
	if !reflect.DeepEqual(want, cfg.Env) {
		t.Errorf("env = %#v, want the nearer spelling of each name and no other: %#v", cfg.Env, want)
	}
}

func TestRefSiblingsNeedAnObject(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "shell.json", body: `["/bin/bash", "-c"]`})
	writeFile(t, fileFixture{dir: dir, name: "name.json", body: `"a-name"`})

	for _, tc := range []struct{ name, body, want string }{
		{"a list", `{"shell": {"$ref": "./shell.json", "extra": 1}}`,
			`$ref "./shell.json": the file is a list, so the keys beside the $ref have nothing to override`},
		{"a single value", `{"name": {"$ref": "./name.json", "extra": 1}}`,
			`$ref "./name.json": the file is a single value, so the keys beside the $ref have nothing to override`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := readTree(t, writeFile(t, fileFixture{dir: dir, name: "app.json", body: tc.body}))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestRefTheDocumentItself(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "cfg/real.yaml", body: "areas:\n  libs:\n    path: pkgs\n"})
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"$ref": "./cfg/real.yaml"}`})

	cfg, _, err := loadApp(t, path, nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got := cfg.Areas["libs"].Path; !reflect.DeepEqual([]string{"pkgs"}, got) {
		t.Errorf("path = %#v", got)
	}
}

func TestRefInsideAFreeFormBlock(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "team.json", body: `{"team": "platform"}`})
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"custom": {"owners": {"$ref": "./team.json"}}}`})

	cfg, _, err := loadApp(t, path, nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	want := map[string]any{"owners": map[string]any{"team": "platform"}}
	if !reflect.DeepEqual(want, cfg.Custom) {
		t.Errorf("custom = %#v, want %#v", cfg.Custom, want)
	}
}

func TestRefTheSameFileTwiceIsNotACycle(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "flow.yaml", body: "build:\n  - build\n"})
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{
		"areas": {
			"libs": {"path": "pkgs", "flow": {"$ref": "./flow.yaml"}},
			"apps": {"path": "apps", "flow": {"$ref": "./flow.yaml"}}
		}
	}`})

	cfg, _, err := loadApp(t, path, nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	for _, name := range []string{"libs", "apps"} {
		if got := cfg.Areas[name].Flow.Build; !reflect.DeepEqual([]string{"build"}, got) {
			t.Errorf("%s build = %#v", name, got)
		}
	}
}

func TestRefCycles(t *testing.T) {
	t.Run("a file referencing itself", func(t *testing.T) {
		dir := t.TempDir()
		path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"areas": {"$ref": "./app.json"}}`})

		_, err := readTree(t, path)
		if !errors.Is(err, ErrRefCycle) {
			t.Fatalf("err = %v, want ErrRefCycle", err)
		}
		want := "$ref cycle: " + path + " (areas) -> " + path +
			"; a file cannot reference itself, directly or through another"
		if err.Error() != want {
			t.Errorf("err = %q, want %q", err, want)
		}
	})

	t.Run("through two more files", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, fileFixture{dir: dir, name: "a.json", body: `{"libs": {"$ref": "./b.json"}}`})
		writeFile(t, fileFixture{dir: dir, name: "b.json", body: `{"path": "pkgs", "flow": {"$ref": "./app.json"}}`})
		path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"areas": {"$ref": "./a.json"}}`})

		_, err := readTree(t, path)
		want := "$ref cycle: " + path + " (areas) -> " + filepath.Join(dir, "a.json") +
			" (libs) -> " + filepath.Join(dir, "b.json") + " (flow) -> " + path
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("err = %v, want it to contain %q", err, want)
		}
	})

	t.Run("two names for one file", func(t *testing.T) {
		dir := t.TempDir()
		path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"areas": {"$ref": "./cfg/../app.json"}}`})

		_, err := readTree(t, path)
		if !errors.Is(err, ErrRefCycle) {
			t.Fatalf("err = %v, want ErrRefCycle", err)
		}
	})

	t.Run("through a folder symlink", func(t *testing.T) {
		dir := t.TempDir()
		path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"areas": {"$ref": "./self/app.json"}}`})
		if err := os.Symlink(dir, filepath.Join(dir, "self")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		// Every hop names the same file by one more "self/", so no two cleaned
		// paths on the chain are equal and the chain check can never fire. The
		// depth cap is what this case is for; it is lowered here because the
		// operating system refuses a path of many symlinks first.
		_, err := NewLoader(Options{OverrideSettings: Settings{MaxRefDepth: 4}}).ReadTree(t.Context(), path)
		if !errors.Is(err, ErrRefDepth) {
			t.Fatalf("err = %v, want ErrRefDepth", err)
		}
	})
}

func TestRefNestingIsCapped(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i <= DefaultMaxRefDepth+1; i++ {
		writeFile(t, fileFixture{dir: dir, name: fmt.Sprintf("f%d.json", i),
			body: fmt.Sprintf(`{"next": {"$ref": "./f%d.json"}}`, i+1)})
	}
	writeFile(t, fileFixture{dir: dir, name: fmt.Sprintf("f%d.json", DefaultMaxRefDepth+2), body: `{"deep": "bottom"}`})
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"custom": {"$ref": "./f0.json"}}`})

	_, err := readTree(t, path)
	if !errors.Is(err, ErrRefDepth) {
		t.Fatalf("err = %v, want ErrRefDepth", err)
	}
	want := fmt.Sprintf("$ref nesting is more than %d files deep", DefaultMaxRefDepth)
	if !strings.Contains(err.Error(), want) {
		t.Errorf("err = %q, want it to contain %q", err, want)
	}
	var chain *RefChainError
	if !errors.As(err, &chain) || len(chain.Chain()) != DefaultMaxRefDepth+2 || chain.Depth() != DefaultMaxRefDepth {
		t.Fatalf("chain = %#v, want every hop named", chain)
	}

	// A chain of exactly the cap loads, which is what makes the cap a cap: the
	// document's own reference is the first of the references counted.
	deep := t.TempDir()
	for i := 0; i < DefaultMaxRefDepth-1; i++ {
		writeFile(t, fileFixture{dir: deep, name: fmt.Sprintf("g%d.json", i),
			body: fmt.Sprintf(`{"next": {"$ref": "./g%d.json"}}`, i+1)})
	}
	writeFile(t, fileFixture{dir: deep, name: fmt.Sprintf("g%d.json", DefaultMaxRefDepth-1), body: `{"deep": "bottom"}`})
	if _, err := readTree(t, writeFile(t, fileFixture{dir: deep, name: "app.json", body: `{"custom": {"$ref": "./g0.json"}}`})); err != nil {
		t.Fatalf("a chain of exactly the cap: %v", err)
	}
}

func TestRefDepthIsConfigurable(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "one.json", body: `{"build": ["one"]}`})
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"flow": {"$ref": "./one.json"}}`})

	l := NewLoader(Options{OverrideSettings: Settings{MaxRefDepth: -1}})
	if _, err := l.ReadTree(t.Context(), path); !errors.Is(err, ErrRefDepth) {
		t.Fatalf("err = %v, want ErrRefDepth", err)
	}
	if _, err := NewLoader(Options{OverrideSettings: Settings{MaxRefDepth: 1}}).ReadTree(t.Context(), path); err != nil {
		t.Fatalf("one hop within a cap of one: %v", err)
	}
}

func TestRefKeyIsConfigurable(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "one.json", body: `{"build": ["one"]}`})
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"flow": {"$include": "./one.json"}}`})
	l := NewLoader(Options{OverrideSettings: Settings{RefKey: "$include"}})

	tree, err := l.ReadTree(t.Context(), path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	want := map[string]any{"flow": map[string]any{"build": []any{"one"}}}
	if !reflect.DeepEqual(want, tree.Root) {
		t.Errorf("root = %#v, want %#v", tree.Root, want)
	}
	// The default key is nothing but a key to this loader.
	other := writeFile(t, fileFixture{dir: dir, name: "other.json", body: `{"flow": {"$ref": "./one.json"}}`})
	tree, err = l.ReadTree(t.Context(), other)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if got := tree.Root["flow"].(map[string]any)["$ref"]; got != "./one.json" {
		t.Errorf("$ref = %#v, want the string the file wrote", got)
	}
}

func TestRefFailures(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name, body, want string
		is               error
	}{
		{name: "missing file", body: `{"env": {"$ref": "./absent.json"}}`,
			want: `env: $ref "./absent.json": cannot read`, is: os.ErrNotExist},
		{name: "unreadable format", body: `{"env": {"$ref": "./env.ini"}}`,
			want: "unsupported config file format", is: ErrUnsupportedFormat},
		{name: "empty file", body: `{"env": {"$ref": "./empty.yaml"}}`,
			want: `env: $ref "./empty.yaml": the file is empty, so the key would have no value`},
		{name: "not a string", body: `{"env": {"$ref": 7}}`,
			want: "env: $ref must name another config file", is: ErrRefTarget},
		{name: "empty string", body: `{"env": {"$ref": "  "}}`,
			want: "env: $ref must name another config file", is: ErrRefTarget},
		{name: "deep inside a list", body: `{"hooks": [{"$ref": "./absent.json"}]}`,
			want: `hooks[0]: $ref "./absent.json": cannot read`},
		{name: "the document itself", body: `{"$ref": "./absent.json"}`,
			want: `the document: $ref "./absent.json": cannot read`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeFile(t, fileFixture{dir: dir, name: "env.ini", body: "A = 1\n"})
			writeFile(t, fileFixture{dir: dir, name: "empty.yaml", body: ""})
			path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: tc.body})

			_, err := readTree(t, path)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
			if tc.is != nil && !errors.Is(err, tc.is) {
				t.Errorf("err = %v, want it to unwrap to %v", err, tc.is)
			}
		})
	}
}

func TestRefListMergesObjects(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "base.yaml", body: "MiXed: base\nKept: base\n"})
	writeFile(t, fileFixture{dir: dir, name: "extra.json", body: `{"mixed": "extra", "Added": "extra"}`})
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"env": {"$ref": ["./base.yaml", "./extra.json"]}}`})

	cfg, tree, err := loadApp(t, path, nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	want := map[string]string{"mixed": "extra", "Kept": "base", "Added": "extra"}
	if !reflect.DeepEqual(want, cfg.Env) {
		t.Errorf("env = %#v, want %#v", cfg.Env, want)
	}
	wantFiles := []string{path, filepath.Join(dir, "base.yaml"), filepath.Join(dir, "extra.json")}
	if !reflect.DeepEqual(wantFiles, tree.Files) {
		t.Errorf("files = %#v, want %#v", tree.Files, wantFiles)
	}
}

func TestRefListConcatenatesLists(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "shell.json", body: `["/bin/bash"]`})
	writeFile(t, fileFixture{dir: dir, name: "flags.yaml", body: "- -e\n- -c\n"})
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"shell": {"$ref": ["./shell.json", "./flags.yaml"]}}`})

	cfg, _, err := loadApp(t, path, nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if want := []string{"/bin/bash", "-e", "-c"}; !reflect.DeepEqual(want, cfg.Shell) {
		t.Errorf("shell = %#v, want %#v in the order the files are named", cfg.Shell, want)
	}
}

func TestRefListOfOneIsTheSameReference(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "flow.json", body: `{"build": ["one"]}`})
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"flow": {"$ref": ["./flow.json"]}}`})

	cfg, _, err := loadApp(t, path, nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got := cfg.Flow.Build; !reflect.DeepEqual([]string{"one"}, got) {
		t.Errorf("build = %#v", got)
	}
}

func TestRefListMixedKindsAreRefused(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "object.json", body: `{"build": ["b"]}`})
	writeFile(t, fileFixture{dir: dir, name: "list.json", body: `["build"]`})
	writeFile(t, fileFixture{dir: dir, name: "single.json", body: `"one"`})

	for _, tc := range []struct{ name, body, want string }{
		{"an object then a list", `{"flow": {"$ref": ["./object.json", "./list.json"]}}`,
			`$ref: "./object.json" holds an object and "./list.json" holds a list`},
		{"a list then an object", `{"shell": {"$ref": ["./list.json", "./object.json"]}}`,
			`$ref: "./list.json" holds a list and "./object.json" holds an object`},
		{"a single value", `{"flow": {"$ref": ["./single.json", "./object.json"]}}`,
			`$ref: "./single.json" holds a single value and "./object.json" holds an object`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := readTree(t, writeFile(t, fileFixture{dir: dir, name: "app.json", body: tc.body}))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
			if !strings.Contains(err.Error(), "the files of one $ref must all hold objects, or all hold lists") {
				t.Errorf("err = %q, want the rule stated", err)
			}
		})
	}
}

func TestRefListSiblingKeysOverrideTheMerge(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "base.yaml", body: "path: pkgs\nversioning: fixed\n"})
	writeFile(t, fileFixture{dir: dir, name: "extra.json", body: `{"versioning": "independent"}`})
	writeFile(t, fileFixture{dir: dir, name: "one.json", body: `["/bin/bash"]`})
	writeFile(t, fileFixture{dir: dir, name: "two.json", body: `["-c"]`})

	path := writeFile(t, fileFixture{dir: dir, name: "app.json",
		body: `{"areas": {"libs": {"$ref": ["./base.yaml", "./extra.json"], "Versioning": "fixed"}}}`})
	cfg, _, err := loadApp(t, path, nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got := cfg.Areas["libs"].Versioning; got != "fixed" {
		t.Errorf("the sibling outranks every file the $ref named: %q", got)
	}
	if got := cfg.Areas["libs"].Path; !reflect.DeepEqual([]string{"pkgs"}, got) {
		t.Errorf("everything it did not override survives the merge: %#v", got)
	}

	list := writeFile(t, fileFixture{dir: dir, name: "list.json", body: `{"shell": {"$ref": ["./one.json", "./two.json"], "extra": 1}}`})
	_, err = readTree(t, list)
	want := "$ref: the files merge to a list, so the keys beside the $ref have nothing to override"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v, want it to contain %q", err, want)
	}
}

func TestRefListFailures(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct{ name, body, want string }{
		{"no files at all", `{"env": {"$ref": []}}`,
			"$ref list must hold at least one path"},
		{"a file that is not named", `{"env": {"$ref": ["./env.yaml", 7]}}`,
			"invalid entry $ref[1]"},
		{"a name that is blank", `{"env": {"$ref": ["./env.yaml", "  "]}}`,
			"invalid entry $ref[1]"},
		{"neither a file nor a list", `{"env": {"$ref": 7}}`,
			"env: $ref must name another config file, a list of files or a script condition"},
		{"a file that is missing", `{"env": {"$ref": ["./env.yaml", "./absent.json"]}}`,
			`env: $ref "./absent.json": cannot read`},
		{"a file that is empty", `{"env": {"$ref": ["./env.yaml", "./empty.yaml"]}}`,
			`env: $ref "./empty.yaml": the file is empty, so the key would have no value`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeFile(t, fileFixture{dir: dir, name: "env.yaml", body: "MiXed: v\n"})
			writeFile(t, fileFixture{dir: dir, name: "empty.yaml", body: ""})
			path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: tc.body})

			_, err := readTree(t, path)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestRefListCycleNamesThePathThatClosedIt(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "first.yaml", body: "MiXed: v\n"})
	writeFile(t, fileFixture{dir: dir, name: "second.json", body: `{"deeper": {"$ref": "./app.json"}}`})
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"env": {"$ref": ["./first.yaml", "./second.json"]}}`})

	_, err := readTree(t, path)
	want := "$ref cycle: " + path + " (env) -> " + filepath.Join(dir, "second.json") + " (deeper) -> " + path
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v, want it to contain %q", err, want)
	}
}

func TestRefListMergesFilesThatSplitFurther(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "cfg/base.json", body: `{"libs": {"path": "pkgs", "flow": {"$ref": "./flow.yaml"}}}`})
	writeFile(t, fileFixture{dir: dir, name: "cfg/extra.json", body: `{"apps": {"path": "apps", "flow": {"$ref": "./flow.yaml"}}}`})
	writeFile(t, fileFixture{dir: dir, name: "cfg/flow.yaml", body: "build:\n  - build\n"})
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"areas": {"$ref": ["./cfg/base.json", "./cfg/extra.json"]}}`})

	cfg, tree, err := loadApp(t, path, nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	for _, name := range []string{"libs", "apps"} {
		if got := cfg.Areas[name].Flow.Build; !reflect.DeepEqual([]string{"build"}, got) {
			t.Errorf("%s build = %#v", name, got)
		}
	}
	want := []string{
		path,
		filepath.Join(dir, "cfg", "base.json"),
		filepath.Join(dir, "cfg", "flow.yaml"),
		filepath.Join(dir, "cfg", "extra.json"),
		filepath.Join(dir, "cfg", "flow.yaml"),
	}
	if !reflect.DeepEqual(want, tree.Files) {
		t.Errorf("files = %#v, want %#v", tree.Files, want)
	}
}

func TestRefListResolvesEachAgainstItsOwnFolder(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "cfg/areas.json", body: `{"$ref": ["./base.json", "../overlay.json"]}`})
	writeFile(t, fileFixture{dir: dir, name: "cfg/base.json", body: `{"libs": {"path": "pkgs"}}`})
	writeFile(t, fileFixture{dir: dir, name: "overlay.json", body: `{"apps": {"path": "apps"}}`})
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"areas": {"$ref": "./cfg/areas.json"}}`})

	cfg, _, err := loadApp(t, path, nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	for name, want := range map[string]string{"libs": "pkgs", "apps": "apps"} {
		if got := cfg.Areas[name].Path; !reflect.DeepEqual([]string{want}, got) {
			t.Errorf("%s path = %#v, want %q", name, got, want)
		}
	}
}

func TestRefEmptyFileInEveryFormat(t *testing.T) {
	for _, name := range []string{"empty.json", "empty.yaml", "empty.toml"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			body := ""
			if name == "empty.json" {
				body = "null" // an empty .json file is not a document at all
			}
			writeFile(t, fileFixture{dir: dir, name: name, body: body})
			path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"env": {"$ref": "./` + name + `"}}`})

			_, err := readTree(t, path)
			want := "the file is empty, so the key would have no value"
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("err = %v, want it to contain %q", err, want)
			}
		})
	}
}

func TestRefRefusalOfADeeperFileNamesEveryHop(t *testing.T) {
	dir := t.TempDir()
	inner := writeFile(t, fileFixture{dir: dir, name: "inner.json", body: `{"deep": {"$ref": 7}}`})
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"custom": {"$ref": "./inner.json"}}`})

	_, err := readTree(t, path)
	want := inner + ": deep: $ref must name another config file"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v, want it to contain %q", err, want)
	}
}

func TestReadTreeNilLoaderIsTheDefaultOne(t *testing.T) {
	var l *Loader
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "flow.json", body: `{"build": ["one"]}`})
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"flow": {"$ref": "./flow.json"}}`})

	tree, err := l.ReadTree(t.Context(), path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	want := map[string]any{"flow": map[string]any{"build": []any{"one"}}}
	if !reflect.DeepEqual(want, tree.Root) {
		t.Errorf("root = %#v, want %#v", tree.Root, want)
	}
}

func TestConcurrentReadsAreIndependent(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "flow.json", body: `{"build": ["one"]}`})
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"flow": {"$ref": "./flow.json"}, "name": "app"}`})
	l := NewLoader(Options{})

	done := make(chan error, 8)
	for i := 0; i < 8; i++ {
		go func() {
			tree, err := l.ReadTree(t.Context(), path)
			if err == nil {
				tree.Settings(l, Overrides{"logLevel": "warn"})
			}
			done <- err
		}()
	}
	for i := 0; i < 8; i++ {
		if err := <-done; err != nil {
			t.Errorf("read: %v", err)
		}
	}
}

func TestCustomParserKeepsItsOwnTree(t *testing.T) {
	ref := map[string]any{"$ref": "child.json"}
	list := []any{ref}
	root := map[string]any{"list": list}
	formats := DefaultFormats()
	formats[".custom"] = func([]byte) (any, error) { return root, nil }
	l := NewLoader(Options{
		Dependencies: Dependencies{
			Formats:  formats,
			ReadFile: func(string) ([]byte, error) { return []byte(`{"name":"loaded"}`), nil },
		},
	})
	tree, err := l.ReadTree(t.Context(), "app.custom")
	if err != nil {
		t.Fatal(err)
	}
	tree.Root["other"] = 1
	if root["other"] != nil || list[0].(map[string]any)["$ref"] != "child.json" || tree.Root["list"].([]any)[0].(map[string]any)["name"] != "loaded" {
		t.Fatalf("parser = %#v, tree = %#v", root, tree.Root)
	}
}
