package config

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	toml "github.com/pelletier/go-toml/v2"
)

func readBack(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(content)
}

func applyEdits(t *testing.T, path string, edits ...Edit) error {
	t.Helper()
	return ApplyEdits(t.Context(), path, edits)
}

func resolveEdit(t *testing.T, path string, keyPath []string) (string, []string, error) {
	t.Helper()
	return NewLoader(Options{}).ResolveEdit(t.Context(), path, keyPath)
}

func TestApplyEditsJSONPreservesEverythingElse(t *testing.T) {
	// Odd but valid: 4-space indent, unsorted keys, and a nested key of the
	// same name the splice must not touch.
	src := `{
    "areas": {"libs": {"path": "pkgs"}},
    "tags": [
        "old"
    ],
    "custom": {"tags": "decoy", "team": "platform"}
}
`
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.json", body: src})
	if err := applyEdits(t, path, Edit{KeyPath: []string{"tags"}, Value: []string{"one", "two"}}); err != nil {
		t.Fatalf("apply: %v", err)
	}

	got := readBack(t, path)
	for _, want := range []string{
		`"areas": {"libs": {"path": "pkgs"}},`,
		`"custom": {"tags": "decoy", "team": "platform"}`,
		`"one"`, `"two"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("result does not contain %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, `"old"`) {
		t.Errorf("the old value survived:\n%s", got)
	}
	if backup := readBack(t, path+BackupSuffix); backup != src {
		t.Errorf("backup =\n%s\nwant the previous bytes", backup)
	}
	// The rewritten file is still a loadable config.
	cfg, _, err := loadApp(t, path, nil)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if len(cfg.Tags) != 2 {
		t.Errorf("tags = %#v", cfg.Tags)
	}
}

func TestApplyEditsJSONNestedPath(t *testing.T) {
	src := `{
    "areas": {"libs": {"versioning": "fixed", "path": ["old", "kept"]}},
    "tags": ["root"]
}
`
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.json", body: src})
	if err := applyEdits(t, path,
		Edit{KeyPath: []string{"areas", "libs", "path"}, Value: []string{"kept"}}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	got := readBack(t, path)
	if strings.Contains(got, `"old"`) || !strings.Contains(got, `"versioning": "fixed"`) {
		t.Errorf("result:\n%s", got)
	}
	if !strings.Contains(got, `"tags": ["root"]`) {
		t.Errorf("the root key was touched:\n%s", got)
	}

	// Emptying a list keeps the key as [] rather than null: a key holding null
	// no longer says "there is nothing here", it says nothing at all.
	if err := applyEdits(t, path,
		Edit{KeyPath: []string{"areas", "libs", "path"}, Value: []string(nil)}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(readBack(t, path)), &doc); err != nil {
		t.Fatalf("the result is not valid JSON: %v", err)
	}
	entry := doc["areas"].(map[string]any)["libs"].(map[string]any)
	if got, ok := entry["path"].([]any); !ok || len(got) != 0 {
		t.Errorf("path = %#v, want an empty list", entry["path"])
	}
}

func TestApplyEditsCreatesOnlyATopLevelKey(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"app.json", `{"areas": {"libs": {}}}`},
		{"app.yaml", "areas:\n  libs: {}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeFile(t, fileFixture{dir: t.TempDir(), name: tc.name, body: tc.body})
			err := applyEdits(t, path,
				Edit{KeyPath: []string{"areas", "apps", "path"}, Value: []string{"x"}})
			if err == nil || !strings.Contains(err.Error(), "not found") {
				t.Fatalf("err = %v", err)
			}
			if _, statErr := os.Stat(path + BackupSuffix); !os.IsNotExist(statErr) {
				t.Error("a failed edit wrote something")
			}
		})
	}
}

func TestApplyEditsAppendsAMissingTopLevelKey(t *testing.T) {
	t.Run("json", func(t *testing.T) {
		path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.json", body: "{\n  \"name\": \"app\"\n}\n"})
		if err := applyEdits(t, path, Edit{KeyPath: []string{"tags"}, Value: []string{"one"}}); err != nil {
			t.Fatalf("apply: %v", err)
		}
		got := readBack(t, path)
		if !strings.Contains(got, `"name": "app",`) || !strings.Contains(got, `"tags": [`) {
			t.Errorf("result:\n%s", got)
		}
	})

	t.Run("json into an empty object", func(t *testing.T) {
		path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.json", body: "{}\n"})
		if err := applyEdits(t, path, Edit{KeyPath: []string{"tags"}, Value: []string{"one"}}); err != nil {
			t.Fatalf("apply: %v", err)
		}
		var doc map[string]any
		if err := json.Unmarshal([]byte(readBack(t, path)), &doc); err != nil {
			t.Fatalf("the result is not valid JSON: %v\n%s", err, readBack(t, path))
		}
	})

	t.Run("yaml", func(t *testing.T) {
		path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.yaml", body: "name: app\n"})
		if err := applyEdits(t, path, Edit{KeyPath: []string{"tags"}, Value: []string{"one"}}); err != nil {
			t.Fatalf("apply: %v", err)
		}
		if got := readBack(t, path); !strings.Contains(got, "tags:") {
			t.Errorf("result:\n%s", got)
		}
	})
}

func TestApplyEditsYAMLKeepsComments(t *testing.T) {
	src := `# the whole file
areas:
  # the one area
  libs:
    path: pkgs
tags:
  - old
`
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.yaml", body: src})
	if err := applyEdits(t, path, Edit{KeyPath: []string{"tags"}, Value: []string{"new"}}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	got := readBack(t, path)
	for _, want := range []string{"# the whole file", "# the one area", "new"} {
		if !strings.Contains(got, want) {
			t.Errorf("result does not contain %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "old") {
		t.Errorf("the old value survived:\n%s", got)
	}
}

func TestApplyEditsYAMLNestedKeyMustBeAMapping(t *testing.T) {
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.yaml", body: "areas: text\n"})
	err := applyEdits(t, path, Edit{KeyPath: []string{"areas", "libs"}, Value: "x"})
	if err == nil || !strings.Contains(err.Error(), `key "areas" is not a mapping`) {
		t.Fatalf("err = %v", err)
	}
}

func TestApplyEditsJSONNestedKeyMustBeAnObject(t *testing.T) {
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.json", body: `{"areas": "text"}`})
	err := applyEdits(t, path, Edit{KeyPath: []string{"areas", "libs"}, Value: "x"})
	if err == nil || !strings.Contains(err.Error(), `key "areas" is not an object`) {
		t.Fatalf("err = %v", err)
	}
}

func TestApplyEditsTopLevelMustBeAnObject(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"app.json", `["a"]`, "top level is not an object"},
		{"app.yaml", "- a\n", "top level is not a mapping"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeFile(t, fileFixture{dir: t.TempDir(), name: tc.name, body: tc.body})
			err := applyEdits(t, path, Edit{KeyPath: []string{"tags"}, Value: []string{"x"}})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestApplyEditsTOMLIsRefused(t *testing.T) {
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.toml", body: "tags = [\"old\"]\n"})
	err := applyEdits(t, path, Edit{KeyPath: []string{"tags"}, Value: []string{"new"}})
	if !errors.Is(err, ErrTOMLEdit) {
		t.Fatalf("err = %v, want ErrTOMLEdit", err)
	}
	if got := readBack(t, path); !strings.Contains(got, "old") {
		t.Errorf("the file changed:\n%s", got)
	}
}

func TestApplyEditsUnknownFormatIsRefused(t *testing.T) {
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.ini", body: "tags = old\n"})
	err := applyEdits(t, path, Edit{KeyPath: []string{"tags"}, Value: []string{"new"}})
	if err == nil || !strings.Contains(err.Error(), "unknown config format") {
		t.Fatalf("err = %v", err)
	}
	err = applyEdits(t, path, Edit{Value: []string{"new"}})
	if err == nil || !strings.Contains(err.Error(), "unknown config format") {
		t.Fatalf("whole-document: err = %v", err)
	}
}

func TestApplyEditsOneWritePerFile(t *testing.T) {
	src := `{"name": "app", "tags": ["old"], "shell": ["sh"]}`
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.json", body: src})
	if err := applyEdits(t, path,
		Edit{KeyPath: []string{"tags"}, Value: []string{"new"}},
		Edit{KeyPath: []string{"shell"}, Value: []string{"bash"}}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	got := readBack(t, path)
	if !strings.Contains(got, "new") || !strings.Contains(got, "bash") {
		t.Errorf("result:\n%s", got)
	}
	if backup := readBack(t, path+BackupSuffix); backup != src {
		t.Errorf("backup = %s, want the pre-edit bytes", backup)
	}
}

func TestApplyEditsThatChangeNothingWriteNothing(t *testing.T) {
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.json", body: "{\n  \"tags\": [\n    \"one\"\n  ]\n}\n"})
	before := readBack(t, path)
	if err := applyEdits(t, path, Edit{KeyPath: []string{"tags"}, Value: []string{"one"}}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if got := readBack(t, path); got != before {
		t.Errorf("the file changed:\n%s", got)
	}
	if _, err := os.Stat(path + BackupSuffix); !os.IsNotExist(err) {
		t.Error("a no-op edit wrote a backup")
	}

	// No edits at all is the same answer, without even reading the file.
	p, err := PrepareEdits(t.Context(), PrepareOptions{OverrideSettings: PrepareSettings{Path: filepath.Join(t.TempDir(), "absent.json")}})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if err := p.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
}

func TestPrepareEditsRendersWithoutWriting(t *testing.T) {
	src := `{"tags": ["old"]}`
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.json", body: src})

	p, err := PrepareEdits(t.Context(), PrepareOptions{OverrideSettings: PrepareSettings{Path: path, Edits: []Edit{{KeyPath: []string{"tags"}, Value: []string{"new"}}}}})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if got := readBack(t, path); got != src {
		t.Errorf("preparing wrote to the file:\n%s", got)
	}
	if p.Path != path {
		t.Errorf("p.Path = %q", p.Path)
	}
	if err := p.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if got := readBack(t, path); !strings.Contains(got, "new") {
		t.Errorf("result:\n%s", got)
	}
}

func TestPreparedEditRefusesTargetReplacedBySymlink(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"tags":["old"]}`})
	target := writeFile(t, fileFixture{dir: dir, name: "other.json", body: `{"tags":["kept"]}`})
	p, err := PrepareEdits(t.Context(), PrepareOptions{OverrideSettings: PrepareSettings{Path: path, Edits: []Edit{{KeyPath: []string{"tags"}, Value: []string{"new"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := p.Commit(); err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Fatalf("commit = %v, want a symlink refusal", err)
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("config alias = %v, %v; want symlink", info, err)
	}
	if got := readBack(t, target); got != `{"tags":["kept"]}` {
		t.Errorf("target changed: %s", got)
	}
	if _, err := os.Lstat(path + BackupSuffix); !os.IsNotExist(err) {
		t.Errorf("backup was written before refusal: %v", err)
	}
}

func TestPrepareEditsRefusesASymbolicLink(t *testing.T) {
	dir := t.TempDir()
	target := writeFile(t, fileFixture{dir: dir, name: "other.json", body: `{"tags":["kept"]}`})
	path := filepath.Join(dir, "app.json")
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	_, err := PrepareEdits(t.Context(), PrepareOptions{OverrideSettings: PrepareSettings{Path: path, Edits: []Edit{{KeyPath: []string{"tags"}, Value: []string{"new"}}}}})
	if err == nil || !strings.Contains(err.Error(), "refusing to rewrite a symbolic link") {
		t.Fatalf("prepare = %v, want a symlink refusal", err)
	}
}

func TestPrepareEditsRefusesADirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.json")
	if err := os.Mkdir(path, fixtureDirectoryMode); err != nil {
		t.Fatal(err)
	}
	_, err := PrepareEdits(t.Context(), PrepareOptions{OverrideSettings: PrepareSettings{Path: path, Edits: []Edit{{KeyPath: []string{"tags"}, Value: []string{"new"}}}}})
	if err == nil || !strings.Contains(err.Error(), path+": refusing to rewrite a non-regular file") {
		t.Fatalf("prepare = %v, want a non-regular refusal", err)
	}
}

func TestPrepareEditsRefusesAFileLargerThanTheCap(t *testing.T) {
	dir := t.TempDir()
	body := `{"tags":["old"],"pad":"` + strings.Repeat("x", maxEditBytes) + `"}`
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: body})
	_, err := PrepareEdits(t.Context(), PrepareOptions{OverrideSettings: PrepareSettings{Path: path, Edits: []Edit{{KeyPath: []string{"tags"}, Value: []string{"new"}}}}})
	if err == nil || !strings.Contains(err.Error(), "refusing to rewrite a file larger than") {
		t.Fatalf("prepare = %v, want a size refusal", err)
	}
}

// replacingYAMLValue swaps the file for a directory while it renders, the one
// moment between the read and the end of preparation a caller controls.
type replacingYAMLValue struct{ path string }

func (v replacingYAMLValue) MarshalYAML() (any, error) {
	if err := os.Remove(v.path); err != nil {
		return nil, err
	}
	return "new", os.Mkdir(v.path, fixtureDirectoryMode)
}

func TestPrepareEditsRefusesATargetReplacedWhileItRenders(t *testing.T) {
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.yaml", body: "name: app\n"})
	_, err := PrepareEdits(t.Context(), PrepareOptions{OverrideSettings: PrepareSettings{Path: path, Edits: []Edit{{KeyPath: []string{"name"}, Value: replacingYAMLValue{path: path}}}}})
	if err == nil || !strings.Contains(err.Error(), "refusing to rewrite a non-regular file") {
		t.Fatalf("prepare = %v, want a non-regular refusal", err)
	}
}

func TestPreparedEditRefusesTargetReplacedByADirectory(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"tags":["old"]}`})
	p, err := PrepareEdits(t.Context(), PrepareOptions{OverrideSettings: PrepareSettings{Path: path, Edits: []Edit{{KeyPath: []string{"tags"}, Value: []string{"new"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, fixtureDirectoryMode); err != nil {
		t.Fatal(err)
	}
	if err := p.Commit(); err == nil || !strings.Contains(err.Error(), "refusing to rewrite a non-regular file") {
		t.Fatalf("commit = %v, want a non-regular refusal", err)
	}
	if info, err := os.Lstat(path); err != nil || !info.IsDir() {
		t.Fatalf("replacement = %v, %v; want the directory kept", info, err)
	}
	if _, err := os.Lstat(path + BackupSuffix); !os.IsNotExist(err) {
		t.Errorf("backup was written before refusal: %v", err)
	}
}

func TestCommitRefusesANonRegularBackupSlot(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"tags":["old"]}`})
	if err := os.Mkdir(path+BackupSuffix, fixtureDirectoryMode); err != nil {
		t.Fatal(err)
	}
	err := applyEdits(t, path, Edit{KeyPath: []string{"tags"}, Value: []string{"new"}})
	if err == nil || !strings.Contains(err.Error(), "saving backup") ||
		!strings.Contains(err.Error(), "refusing to rewrite a non-regular file") {
		t.Fatalf("apply = %v, want a backup refusal", err)
	}
	if got := readBack(t, path); got != `{"tags":["old"]}` {
		t.Errorf("config changed: %s", got)
	}
}

func TestCommitKeepsTheFilesPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.json")
	if err := os.WriteFile(path, []byte(`{"tags": ["old"]}`), privateFixtureMode); err != nil {
		t.Fatal(err)
	}
	original, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := applyEdits(t, path, Edit{KeyPath: []string{"tags"}, Value: []string{"new"}}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	for _, p := range []string{path, path + BackupSuffix} {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := info.Mode().Perm(), original.Mode().Perm(); got != want {
			t.Errorf("%s is %v, want %v", p, got, want)
		}
	}
}

func TestPrepareEditsOnAnAbsentFile(t *testing.T) {
	_, err := PrepareEdits(t.Context(), PrepareOptions{OverrideSettings: PrepareSettings{Path: filepath.Join(t.TempDir(), "absent.json"), Edits: []Edit{{KeyPath: []string{"tags"}, Value: []string{"x"}}}}})
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v", err)
	}
}

func TestApplyEditsWritesAWholeDocument(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"app.json", "[\n  \"old\"\n]\n"},
		{"app.yaml", "- old\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeFile(t, fileFixture{dir: t.TempDir(), name: tc.name, body: tc.body})
			if err := applyEdits(t, path, Edit{Value: []string{"new"}}); err != nil {
				t.Fatalf("apply: %v", err)
			}
			got := readBack(t, path)
			if !strings.Contains(got, "new") || strings.Contains(got, "old") {
				t.Errorf("result:\n%s", got)
			}
		})
	}

	t.Run("an emptied list is not null", func(t *testing.T) {
		path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.json", body: "[\"old\"]\n"})
		if err := applyEdits(t, path, Edit{Value: []string(nil)}); err != nil {
			t.Fatalf("apply: %v", err)
		}
		if got := strings.TrimSpace(readBack(t, path)); got != "[]" {
			t.Errorf("result = %q, want []", got)
		}
	})
}

// TestApplyEditsYAMLUnsupportedWholeDocumentValueReturnsError covers yaml.v3's
// unsupported-kind panic at the whole-document encoding boundary. ApplyEdits
// exposes an error and leaves both the source and backup absent from mutation.
func TestApplyEditsYAMLUnsupportedWholeDocumentValueReturnsError(t *testing.T) {
	const src = "name: app\n"
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "fragment.yaml", body: src})
	err := applyEdits(t, path, Edit{Value: make(chan int)})
	if err == nil || !strings.Contains(err.Error(), "cannot marshal type: chan int") {
		t.Fatalf("ApplyEdits = %v; want unsupported YAML value error", err)
	}
	if got := readBack(t, path); got != src {
		t.Fatalf("source changed after refused edit:\n%s", got)
	}
	if _, statErr := os.Stat(path + BackupSuffix); !os.IsNotExist(statErr) {
		t.Fatalf("refused edit created a backup: %v", statErr)
	}
}

type panickingYAMLMarshaler struct{}

func (panickingYAMLMarshaler) MarshalYAML() (any, error) { panic("custom YAML marshal panic") }

// TestApplyEditsYAMLDoesNotRecoverACallerPanic keeps encodeYAML's recovery
// limited to yaml.v3's known unsupported-kind panic. A custom marshaler still
// owns its panic and the caller sees it unchanged.
func TestApplyEditsYAMLDoesNotRecoverACallerPanic(t *testing.T) {
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "fragment.yaml", body: "name: app\n"})
	defer func() {
		if got := recover(); got != "custom YAML marshal panic" {
			t.Fatalf("recovered %v; want the custom marshaler panic", got)
		}
	}()
	_ = applyEdits(t, path, Edit{Value: panickingYAMLMarshaler{}})
}

func TestRenderKeyTOML(t *testing.T) {
	got, err := RenderKeyTOML([]string{"areas", "libs", "path"}, []string{"pkgs"})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	var doc map[string]any
	if err := toml.Unmarshal([]byte(got), &doc); err != nil {
		t.Fatalf("the snippet is not valid TOML: %v\n%s", err, got)
	}
	entry := doc["areas"].(map[string]any)["libs"].(map[string]any)
	if want := []any{"pkgs"}; len(entry["path"].([]any)) != len(want) {
		t.Errorf("snippet:\n%s", got)
	}

	// No key path at all is the value on its own.
	if _, err := RenderKeyTOML(nil, map[string]any{"a": 1}); err != nil {
		t.Fatalf("render: %v", err)
	}
	if _, err := RenderKeyTOML([]string{"a"}, func() {}); err == nil {
		t.Error("a value TOML cannot render should say so")
	}
}

// TestStringMapAt reads what the file holds, key for key, because a write has
// to start from that rather than from a merged, validated view.
func TestStringMapAt(t *testing.T) {
	dir := t.TempDir()
	l := NewLoader(Options{})

	t.Run("every format", func(t *testing.T) {
		for _, tc := range []struct{ name, body string }{
			{"app.json", `{"env": {"MiXed": "v"}}`},
			{"app.yaml", "env:\n  MiXed: v\n"},
			{"app.toml", "[env]\nMiXed = \"v\"\n"},
		} {
			got, err := l.StringMapAt(t.Context(), writeFile(t, fileFixture{dir: dir, name: tc.name, body: tc.body}), []string{"env"})
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			if len(got) != 1 || got["MiXed"] != "v" {
				t.Errorf("%s: %#v", tc.name, got)
			}
		}
	})

	t.Run("a key the file does not carry", func(t *testing.T) {
		got, err := l.StringMapAt(t.Context(), writeFile(t, fileFixture{dir: dir, name: "none.json", body: `{}`}), []string{"env"})
		if err != nil || got != nil {
			t.Errorf("got %#v, err %v; want no map and no error", got, err)
		}
	})

	t.Run("a nested key, matched case-insensitively", func(t *testing.T) {
		path := writeFile(t, fileFixture{dir: dir, name: "nested.json", body: `{"Areas": {"libs": {"Env": {"A": "1"}}}}`})
		got, err := l.StringMapAt(t.Context(), path, []string{"areas", "libs", "env"})
		if err != nil || got["A"] != "1" {
			t.Errorf("got %#v, err %v", got, err)
		}
	})

	t.Run("through a $ref", func(t *testing.T) {
		writeFile(t, fileFixture{dir: dir, name: "env.yaml", body: "MiXed: v\n"})
		path := writeFile(t, fileFixture{dir: dir, name: "ref.json", body: `{"env": {"$ref": "./env.yaml"}}`})
		got, err := l.StringMapAt(t.Context(), path, []string{"env"})
		if err != nil || got["MiXed"] != "v" {
			t.Errorf("got %#v, err %v", got, err)
		}
	})

	t.Run("a value that is not an object", func(t *testing.T) {
		path := writeFile(t, fileFixture{dir: dir, name: "flat.json", body: `{"env": "text"}`})
		_, err := l.StringMapAt(t.Context(), path, []string{"env"})
		if err == nil || !strings.Contains(err.Error(), "env is not an object") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("a value that is not a string", func(t *testing.T) {
		path := writeFile(t, fileFixture{dir: dir, name: "num.json", body: `{"env": {"A": 1}}`})
		_, err := l.StringMapAt(t.Context(), path, []string{"env"})
		if err == nil || !strings.Contains(err.Error(), "env.A is not a string") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("a file that cannot be read", func(t *testing.T) {
		_, err := l.StringMapAt(t.Context(), filepath.Join(dir, "absent.json"), []string{"env"})
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestResolveEditFollowsARef(t *testing.T) {
	dir := t.TempDir()
	inner := writeFile(t, fileFixture{dir: dir, name: "areas.json", body: `{"libs": {"path": ["pkgs"]}}`})
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"areas": {"$ref": "./areas.json"}}`})

	file, keyPath, err := resolveEdit(t, path, []string{"areas", "libs", "path"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if file != inner || !strings.EqualFold(strings.Join(keyPath, "."), "libs.path") {
		t.Errorf("resolve = %q, %#v", file, keyPath)
	}
}

func TestResolveEditFollowsAChain(t *testing.T) {
	dir := t.TempDir()
	last := writeFile(t, fileFixture{dir: dir, name: "path.json", body: `["pkgs"]`})
	writeFile(t, fileFixture{dir: dir, name: "libs.json", body: `{"path": {"$ref": "./path.json"}}`})
	writeFile(t, fileFixture{dir: dir, name: "areas.json", body: `{"libs": {"$ref": "./libs.json"}}`})
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"areas": {"$ref": "./areas.json"}}`})

	file, keyPath, err := resolveEdit(t, path, []string{"areas", "libs", "path"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if file != last || len(keyPath) != 0 {
		t.Errorf("resolve = %q, %#v; want the referenced document itself", file, keyPath)
	}
}

func TestResolveEditPrefersTheKeyBesideTheRef(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "areas.json", body: `{"libs": {"path": ["old"]}}`})
	path := writeFile(t, fileFixture{dir: dir, name: "app.json",
		body: `{"areas": {"$ref": "./areas.json", "libs": {"path": ["beside"]}}}`})

	file, keyPath, err := resolveEdit(t, path, []string{"areas", "libs", "path"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if file != path || len(keyPath) != 3 {
		t.Errorf("resolve = %q, %#v; want the file that wrote the sibling", file, keyPath)
	}
}

func TestResolveEditRefusals(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "one.json", body: `{"libs": {"path": ["a"]}}`})
	writeFile(t, fileFixture{dir: dir, name: "two.json", body: `{"apps": {"path": ["b"]}}`})

	t.Run("composed", func(t *testing.T) {
		path := writeFile(t, fileFixture{dir: dir, name: "composed.json",
			body: `{"areas": {"$ref": "./one.json", "extra": {"path": ["x"]}}}`})
		_, _, err := resolveEdit(t, path, []string{"areas"})
		if !errors.Is(err, ErrRefEdit) {
			t.Fatalf("err = %v, want ErrRefEdit", err)
		}
		want := "areas: a key composed from a $ref and the keys beside it cannot be rewritten in place;" +
			" write areas beside the $ref, or leave the $ref as the whole value"
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %q, want it to contain %q", err, want)
		}
	})

	t.Run("merged", func(t *testing.T) {
		path := writeFile(t, fileFixture{dir: dir, name: "merged.json", body: `{"areas": {"$ref": ["./one.json", "./two.json"]}}`})
		_, _, err := resolveEdit(t, path, []string{"areas", "libs", "path"})
		if !errors.Is(err, ErrMultiRefEdit) {
			t.Fatalf("err = %v, want ErrMultiRefEdit", err)
		}
		want := "write path beside the $ref, or point the $ref at a single file"
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %q, want it to contain %q", err, want)
		}
	})

	t.Run("merged with the key written beside it", func(t *testing.T) {
		path := writeFile(t, fileFixture{dir: dir, name: "beside.json",
			body: `{"areas": {"$ref": ["./one.json", "./two.json"], "libs": {"path": ["x"]}}}`})
		file, _, err := resolveEdit(t, path, []string{"areas", "libs", "path"})
		if err != nil || file != path {
			t.Fatalf("file = %q, err = %v", file, err)
		}
	})

	t.Run("a reference naming nothing readable", func(t *testing.T) {
		path := writeFile(t, fileFixture{dir: dir, name: "bad.json", body: `{"areas": {"$ref": 7}}`})
		_, _, err := resolveEdit(t, path, []string{"areas", "libs"})
		if !errors.Is(err, ErrRefTarget) {
			t.Fatalf("err = %v, want ErrRefTarget", err)
		}
	})
}

func TestResolveEditFollowsAListOfOne(t *testing.T) {
	dir := t.TempDir()
	inner := writeFile(t, fileFixture{dir: dir, name: "areas.json", body: `{"libs": {"path": ["pkgs"]}}`})
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"areas": {"$ref": ["./areas.json"]}}`})

	file, _, err := resolveEdit(t, path, []string{"areas", "libs", "path"})
	if err != nil || file != inner {
		t.Fatalf("file = %q, err = %v", file, err)
	}
}

func TestResolveEditLeavesAPlainKeyAlone(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"areas": {"libs": {"path": ["pkgs"]}}, "tags": ["a"]}`})

	for _, keyPath := range [][]string{
		{"areas", "libs", "path"},
		{"tags"},
		{"absent"},
		{"tags", "deeper"},
		{"areas", "libs", "path", "deeper"},
	} {
		file, got, err := resolveEdit(t, path, keyPath)
		if err != nil {
			t.Fatalf("%v: %v", keyPath, err)
		}
		if file != path || len(got) != len(keyPath) {
			t.Errorf("%v resolved to %q, %#v", keyPath, file, got)
		}
	}

	// A document that is not an object holds no key path at all.
	list := writeFile(t, fileFixture{dir: dir, name: "list.json", body: `["a"]`})
	if file, _, err := resolveEdit(t, list, []string{"tags"}); err != nil || file != list {
		t.Errorf("file = %q, err = %v", file, err)
	}
}

func TestResolveEditNestingIsCapped(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i <= DefaultMaxRefDepth+1; i++ {
		writeFile(t, fileFixture{dir: dir, name: "f" + itoa(i) + ".json", body: `{"next": {"$ref": "./f` + itoa(i+1) + `.json"}}`})
	}
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"custom": {"$ref": "./f0.json"}}`})

	keyPath := []string{"custom"}
	for i := 0; i <= DefaultMaxRefDepth+1; i++ {
		keyPath = append(keyPath, "next")
	}
	_, _, err := resolveEdit(t, path, keyPath)
	if err == nil || !strings.Contains(err.Error(), "$ref nesting is more than 32 files deep") {
		t.Fatalf("err = %v", err)
	}

	// A path of many keys through one file is not nesting, and is not capped.
	deep := map[string]any{}
	node := deep
	keys := make([]string, 0, DefaultMaxRefDepth+2)
	for i := 0; i <= DefaultMaxRefDepth+1; i++ {
		key := "k" + itoa(i)
		child := map[string]any{}
		node[key] = child
		node = child
		keys = append(keys, key)
	}
	flat := writeJSON(t, jsonFixture{dir: dir, name: "deep.json", value: deep})
	file, inner, err := resolveEdit(t, flat, keys)
	if err != nil || file != flat || len(inner) != len(keys) {
		t.Fatalf("file = %q, keys = %d, err = %v", file, len(inner), err)
	}
}

func TestResolveEditReadsAFileItCannotParse(t *testing.T) {
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.json", body: "{not json"})
	_, _, err := resolveEdit(t, path, []string{"tags"})
	if err == nil || !strings.Contains(err.Error(), "cannot read "+path) {
		t.Fatalf("err = %v", err)
	}
}

// itoa keeps the fixture builders free of a format import.
func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var buf [8]byte
	n := len(buf)
	for i > 0 {
		n--
		buf[n] = byte('0' + i%10)
		i /= 10
	}
	return string(buf[n:])
}

func TestEditEscapesNewJSONKey(t *testing.T) {
	const key = "a\"b\\c"
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "config.json", body: "{}"})
	if err := ApplyEdits(t.Context(), path, []Edit{{KeyPath: []string{key}, Value: "value"}}); err != nil {
		t.Fatal(err)
	}
	tree, err := readTree(t, path)
	if err != nil {
		t.Fatal(err)
	}
	if tree.Root[key] != "value" {
		t.Errorf("inserted key missing from %v", tree.Root)
	}
}

func TestCancellationPreventsReadsAndEdits(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	loader := NewLoader(Options{
		Dependencies: Dependencies{
			ReadFile: func(path string) ([]byte, error) {
				t.Fatalf("read %s after cancellation", path)
				return nil, nil
			},
		},
	})
	if _, err := loader.ReadTree(ctx, "config.json"); !errors.Is(err, context.Canceled) {
		t.Errorf("ReadTree returned %v", err)
	}
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "config.json", body: "{}"})
	if err := ApplyEdits(ctx, path, []Edit{{KeyPath: []string{"name"}, Value: "changed"}}); !errors.Is(err, context.Canceled) {
		t.Errorf("ApplyEdits returned %v", err)
	}
	if readBack(t, path) != "{}" {
		t.Error("canceled edit changed the file")
	}
	if _, err := os.Stat(path + BackupSuffix); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("unexpected backup status: %v", err)
	}
}

func TestResolveTreePropagatesCancellationDuringRead(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	loader := NewLoader(Options{
		Dependencies: Dependencies{
			ReadFile: func(string) ([]byte, error) {
				cancel()
				return []byte("{}"), nil
			},
		},
	})
	resolver := Resolver{Candidates: func(string) ([]string, error) { return []string{"config.json"}, nil }}
	found, err := loader.ResolveTree(ctx, t.TempDir(), resolver)
	if !errors.Is(err, context.Canceled) || found.Path != "" {
		t.Fatalf("resolution after cancellation: %+v, %v", found, err)
	}
}

func TestStringMapAtReportsFirstInvalidKey(t *testing.T) {
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.json", body: `{"env":{"Z":1,"A":2}}`})
	for range 10 {
		_, err := (*Loader)(nil).StringMapAt(t.Context(), path, []string{"env"})
		if err == nil || !strings.Contains(err.Error(), "env.A") {
			t.Fatalf("first invalid key: %v", err)
		}
	}
}

func TestEditPreservesYAMLAnchorAndInlineComment(t *testing.T) {
	const body = "count: &size 1 # number of workers\ncopy: *size\n"
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.yaml", body: body})
	if err := applyEdits(t, path, Edit{KeyPath: []string{"count"}, Value: 2}); err != nil {
		t.Fatal(err)
	}
	tree, err := readTree(t, path)
	if err != nil || tree.Root["copy"] != 2 || !strings.Contains(readBack(t, path), "# number of workers") {
		t.Fatalf("lost YAML metadata: %s, error %v", readBack(t, path), err)
	}
}

func TestEditRefusesMalformedOrMultipleDocuments(t *testing.T) {
	for name, body := range map[string]string{
		"app.json": `{"name":"old","trailing":}`,
		"app.yaml": "name: old\n---\nname: retained\n",
	} {
		path := writeFile(t, fileFixture{dir: t.TempDir(), name: name, body: body})
		err := applyEdits(t, path, Edit{KeyPath: []string{"name"}, Value: "new"})
		if err == nil || readBack(t, path) != body {
			t.Fatalf("unsafe edit of %s: %v", name, err)
		}
	}
}

func TestEditRefusesOrphanedYAMLAlias(t *testing.T) {
	const body = "workers:\n  count: &size 1\ncopy: *size\n"
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.yaml", body: body})
	err := applyEdits(t, path, Edit{KeyPath: []string{"workers"}, Value: 2})
	if err == nil || readBack(t, path) != body {
		t.Fatalf("orphaned alias: %v", err)
	}
}

func TestEditWithReferencesDisabled(t *testing.T) {
	l := NewLoader(Options{OverrideSettings: Settings{MaxRefDepth: -1}})
	dir := t.TempDir()
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"size":3}`})
	if file, _, err := l.ResolveEdit(t.Context(), path, []string{"size"}); err != nil || file != path {
		t.Fatalf("plain key resolved to %q, error %v", file, err)
	}
	ref := writeFile(t, fileFixture{dir: dir, name: "ref.json", body: `{"$ref":"app.json"}`})
	if _, _, err := l.ResolveEdit(t.Context(), ref, []string{"size"}); err == nil {
		t.Fatal("followed a disabled reference")
	}
}

func TestEndToEndAmbiguousEdit(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"duplicate.json", `{"db":{"port":1,"port":2}}`},
		{"parent.json", `{"Db":{"port":1},"other":[1,2],"db":{"port":2}}`},
		{"escaped.json", `{"db":{"port":1,"p\u004frt":2}}`},
		{"parent.yaml", "Db: {port: 1}\ndb: {port: 2}\n"},
		{"nested.yaml", "db: {port: 1, PORT: 2}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeFile(t, fileFixture{dir: t.TempDir(), name: tc.name, body: tc.body})
			err := applyEdits(t, path, Edit{KeyPath: []string{"db", "port"}, Value: 3})
			if !errors.Is(err, ErrFoldCollision) {
				t.Errorf("ambiguous edit returned %v", err)
			}
			if content, err := os.ReadFile(path); err != nil || string(content) != tc.body {
				t.Errorf("input changed: %q, %v", content, err)
			}
			if _, err := os.Stat(path + BackupSuffix); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("unexpected backup status: %v", err)
			}
		})
	}
}

func TestEndToEndAmbiguousReferenceOwner(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"db":{"$ref":"local.json"},"DB":{"$ref":"other.json"}}`})
	for _, name := range []string{"local.json", "other.json"} {
		writeFile(t, fileFixture{dir: dir, name: name, body: `{"port":1}`})
	}
	if target, _, err := resolveEdit(t, path, []string{"db", "port"}); !errors.Is(err, ErrFoldCollision) {
		t.Fatalf("ambiguous owner resolved to %q, %v", target, err)
	}
}

func TestEndToEndOversizedEditResult(t *testing.T) {
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.json", body: "{}"})
	_, err := PrepareEdits(t.Context(), PrepareOptions{OverrideSettings: PrepareSettings{Path: path, Edits: []Edit{{KeyPath: []string{"text"}, Value: strings.Repeat("x", maxEditBytes)}}}})
	if err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("prepared an uneditable result: %v", err)
	}
}
