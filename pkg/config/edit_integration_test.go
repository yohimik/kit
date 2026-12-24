package config

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestEndToEndNumericYAMLReferenceOwner(t *testing.T) {
	dir := t.TempDir()
	root := writeFile(t, fileFixture{dir: dir, name: "app.yaml", body: "areas:\n  42: {$ref: area.yaml}\n"})
	target := writeFile(t, fileFixture{dir: dir, name: "area.yaml", body: "path: old\n"})
	before, _, err := loadApp(t, root, nil)
	if err != nil || !slices.Equal(before.Areas["42"].Path, []string{"old"}) {
		t.Fatalf("load returned %+v, %v", before, err)
	}
	owner, keys, err := resolveEdit(t, root, []string{"areas", "42", "path"})
	if err != nil || owner != target || !slices.Equal(keys, []string{"path"}) {
		t.Fatalf("owner %q %q, error %v", owner, keys, err)
	}
	if err := applyEdits(t, owner, Edit{KeyPath: keys, Value: "new"}); err != nil {
		t.Fatal(err)
	}
	after, _, err := loadApp(t, root, nil)
	if err != nil || !slices.Equal(after.Areas["42"].Path, []string{"new"}) {
		t.Fatalf("reload returned %+v, %v", after, err)
	}
}

func TestEndToEndEditNormalizedYAMLKey(t *testing.T) {
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "workers.yaml", body: "areas:\n  0x2a:\n    path: old\n"})
	owner, keys, err := resolveEdit(t, path, []string{"areas", "42", "path"})
	if err != nil {
		t.Fatal(err)
	}
	if err := applyEdits(t, owner, Edit{KeyPath: keys, Value: "new"}); err != nil {
		t.Fatal(err)
	}
	after, _, err := loadApp(t, path, nil)
	if err != nil || !slices.Equal(after.Areas["42"].Path, []string{"new"}) {
		t.Fatalf("reload returned %+v, %v", after, err)
	}
}

func TestEndToEndInsertLiteralYAMLKeys(t *testing.T) {
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "settings.yaml", body: "name: app\n"})
	if err := applyEdits(t, path, Edit{KeyPath: []string{"0x2a"}, Value: "text"}, Edit{KeyPath: []string{"null"}, Value: "present"}); err != nil {
		t.Fatal(err)
	}
	tree, err := readTree(t, path)
	if err != nil || tree.Root["0x2a"] != "text" || tree.Root["null"] != "present" {
		t.Fatalf("literal keys changed: %v, %v", tree, err)
	}
}

func TestEndToEndEditBatchRoundTrip(t *testing.T) {
	for _, format := range []string{"json", "yaml"} {
		t.Run(format, func(t *testing.T) {
			rec := newRecorder(LevelTrace)
			ctx := WithLogger(t.Context(), rec)
			path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app." + format, body: "{}\n"})
			edits := []Edit{
				{KeyPath: []string{"name"}, Value: "app"},
				{KeyPath: []string{"flow"}, Value: map[string]any{"build": []string{"old"}}},
				{KeyPath: []string{"flow", "build"}, Value: []string{"new"}},
				{KeyPath: []string{"tags"}, Value: []string(nil)},
			}
			batch, err := PrepareEdits(ctx, PrepareOptions{Path: path, Edits: edits})
			if err != nil {
				t.Fatal(err)
			}
			event, ok := rec.first(EventEditPrepared)
			if !ok || !event.fields["changed"].Flag() || event.fields["changed"].Value() != true || event.fields["edits"].Number() != int64(len(edits)) || readBack(t, path) != "{}\n" {
				t.Fatalf("invalid preview %+v", event)
			}
			if err := batch.Commit(); err != nil {
				t.Fatal(err)
			}
			committed, ok := rec.first(EventEditCommitted)
			if !ok || committed.level.String() != "info" || committed.fields["backup"].Text() != path+BackupSuffix || readBack(t, path+BackupSuffix) != "{}\n" {
				t.Fatalf("incorrect backup event: %+v", committed)
			}
			cfg, _, err := loadApp(t, path, nil)
			if err != nil || cfg.Name != "app" || cfg.Flow == nil || !slices.Equal(cfg.Flow.Build, []string{"new"}) || cfg.Tags == nil || len(cfg.Tags) != 0 {
				t.Fatalf("reload: %+v, %v", cfg, err)
			}
			if err := ApplyEdits(ctx, path, edits[:1]); err != nil || readBack(t, path+BackupSuffix) != "{}\n" {
				t.Fatalf("no-op replaced the backup: %v", err)
			}
		})
	}
}

func TestEndToEndEditNilValues(t *testing.T) {
	edits := []Edit{
		{KeyPath: []string{"name"}, Value: nil},
		{KeyPath: []string{"loglevel"}, Value: (*string)(nil)},
		{KeyPath: []string{"tags"}, Value: []string(nil)},
		{KeyPath: []string{"env"}, Value: map[string]string(nil)},
		{KeyPath: []string{"custom"}, Value: map[string]any(nil)},
	}
	for _, tc := range []struct{ name, body string }{
		{"app.json", `{"name": "old", "loglevel": "debug", "tags": ["old"], "env": {"a": "b"}, "custom": {"a": 1}}` + "\n"},
		{"app.yaml", "name: old\nloglevel: debug\ntags: [old]\nenv: {a: b}\ncustom: {a: 1}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeFile(t, fileFixture{dir: t.TempDir(), name: tc.name, body: tc.body})
			if err := applyEdits(t, path, edits...); err != nil {
				t.Fatal(err)
			}
			tree, err := readTree(t, path)
			if err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"name", "loglevel"} {
				if value, isPresent := tree.Root[key]; !isPresent || value != nil {
					t.Fatalf("%s = %#v, want null in\n%s", key, value, readBack(t, path))
				}
			}
			for _, key := range []string{"env", "custom"} {
				if object, isObject := tree.Root[key].(map[string]any); !isObject || len(object) != 0 {
					t.Fatalf("%s = %#v, want an empty object in\n%s", key, tree.Root[key], readBack(t, path))
				}
			}
			cfg := appConfig{Name: "kept", LogLevel: "kept", Env: map[string]string{"kept": "value"}}
			if err := DecodeObject(tree.Settings(NewLoader(Options{}), nil), "", appFields(&cfg)); err != nil {
				t.Fatal(err)
			}
			if cfg.Name != "kept" || cfg.LogLevel != "kept" || cfg.Tags == nil || len(cfg.Tags) != 0 || cfg.Env["kept"] != "value" {
				t.Fatalf("reload: %+v from\n%s", cfg, readBack(t, path))
			}
		})
	}
	for _, tc := range []struct {
		name  string
		value any
		want  string
	}{
		{"null.json", nil, "null"},
		{"null.yaml", nil, "null"},
		{"pointer.json", (*string)(nil), "null"},
		{"list.json", []string(nil), "[]"},
		{"list.yaml", []string(nil), "[]"},
		{"map.json", map[string]any(nil), "{}"},
		{"map.yaml", map[string]any(nil), "{}"},
		{"strings.json", map[string]string(nil), "{}"},
	} {
		t.Run("document "+tc.name, func(t *testing.T) {
			path := writeFile(t, fileFixture{dir: t.TempDir(), name: tc.name, body: "{\"name\": \"old\"}\n"})
			if err := applyEdits(t, path, Edit{Value: tc.value}); err != nil {
				t.Fatal(err)
			}
			if got := strings.TrimSpace(readBack(t, path)); got != tc.want {
				t.Fatalf("document = %q, want %q", got, tc.want)
			}
		})
	}
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.json", body: "{\"name\": \"old\"}\n"})
	if err := applyEdits(t, path, Edit{Value: map[string]any(nil)}); err != nil {
		t.Fatal(err)
	}
	if cfg, _, err := loadApp(t, path, nil); err != nil || cfg.Name != "" {
		t.Fatalf("empty document reload: %+v, %v", cfg, err)
	}
}

func TestEndToEndReplaceReferencedDocument(t *testing.T) {
	for _, name := range []string{"tags.yaml", "tags.json"} {
		dir := t.TempDir()
		path := writeFile(t, fileFixture{dir: dir, name: "app.yaml", body: "tags: {$ref: " + name + "}\n"})
		target := writeFile(t, fileFixture{dir: dir, name: name, body: "[1,2]\n"})
		owner, keys, err := resolveEdit(t, path, []string{"tags"})
		if err != nil || owner != target || len(keys) != 0 {
			t.Fatalf("list owner: %q, %q, %v", owner, keys, err)
		}
		if err := applyEdits(t, owner, Edit{KeyPath: keys, Value: []string{"stable"}}); err != nil {
			t.Fatal(err)
		}
		cfg, _, err := loadApp(t, path, nil)
		if err != nil || !slices.Equal(cfg.Tags, []string{"stable"}) || readBack(t, target+BackupSuffix) != "[1,2]\n" {
			t.Fatalf("list replacement: %+v, %v", cfg, err)
		}
	}
}

func TestEndToEndRejectedEditPreservesFiles(t *testing.T) {
	bad := make(chan int)
	for _, tc := range []struct {
		name, body string
		keys       []string
		value      any
	}{
		{"malformed.json", `{"name":"old",}`, []string{"name"}, "new"},
		{"array.json", "[]", []string{"name"}, "new"},
		{"array.yaml", "[]", []string{"name"}, "new"},
		{"multiple.yaml", "name: old\n---\nname: retained\n", []string{"name"}, "new"},
		{"invalid.yaml", "name: [", []string{"name"}, "new"},
		{"tail.yaml", "name: old\n---\nname: [", []string{"name"}, "new"},
		{"unknown.ini", "name=old", []string{"name"}, "new"},
		{"whole.yaml", "name: old", nil, bad},
		{"whole.json", "{}", nil, bad},
		{"value.yaml", "name: old", []string{"name"}, bad},
		{"value.json", "{}", []string{"name"}, bad},
		{"alias.yaml", "flow: {build: &steps [one]}\nshell: *steps\n", []string{"flow"}, "invalid"},
		{"scalar.yaml", "flow: 1", []string{"flow", "build"}, "new"},
		{"scalar.json", `{"flow":1}`, []string{"flow", "build"}, "new"},
		{"missing.yaml", "flow: {}", []string{"flow", "build"}, "new"},
		{"missing.json", `{"flow":{}}`, []string{"flow", "build"}, "new"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := writeFile(t, fileFixture{dir: dir, name: tc.name, body: tc.body})
			backup := writeFile(t, fileFixture{dir: dir, name: tc.name + BackupSuffix, body: "previous"})
			err := applyEdits(t, path, Edit{KeyPath: tc.keys, Value: tc.value})
			if err == nil || !strings.Contains(err.Error(), path) || readBack(t, path) != tc.body || readBack(t, backup) != "previous" {
				t.Fatalf("edit changed input or backup, error %v", err)
			}
		})
	}
}

func TestEndToEndTOMLEditFallback(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, fileFixture{dir: dir, name: "app.toml", body: "[flow]\nbuild=['old']\n"})
	keys := []string{"flow", "build"}
	value := []string{"test", "compile"}
	if err := applyEdits(t, path, Edit{KeyPath: keys, Value: value}); !errors.Is(err, ErrTOMLEdit) {
		t.Fatalf("TOML edit: %v", err)
	}
	snippet, err := RenderKeyTOML(keys, value)
	if err != nil {
		t.Fatal(err)
	}
	preview := writeFile(t, fileFixture{dir: dir, name: "preview.toml", body: snippet})
	cfg, _, err := loadApp(t, preview, nil)
	if err != nil || cfg.Flow == nil || !slices.Equal(cfg.Flow.Build, value) {
		t.Fatalf("unusable suggestion %q: %v", snippet, err)
	}
}

type cancelingValue struct{ cancel context.CancelFunc }

func (v cancelingValue) MarshalJSON() ([]byte, error) {
	v.cancel()
	return []byte(`"canceled"`), nil
}

func TestEndToEndCanceledEditBatch(t *testing.T) {
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.json", body: "{}"})
	for _, stage := range []string{"before", "between", "after"} {
		ctx, cancel := context.WithCancel(t.Context())
		edits := []Edit{{KeyPath: []string{"name"}, Value: cancelingValue{cancel}}}
		switch stage {
		case "before":
			cancel()
		case "between":
			edits = append(edits, Edit{KeyPath: []string{"tags"}, Value: []string{"new"}})
		}
		err := ApplyEdits(ctx, path, edits)
		cancel()
		if !errors.Is(err, context.Canceled) || readBack(t, path) != "{}" {
			t.Fatalf("canceled %s: %v", stage, err)
		}
		if _, err := os.Stat(path + BackupSuffix); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("backup on cancellation: %v", err)
		}
	}
}

func TestEndToEndEditSourceFailures(t *testing.T) {
	dir := t.TempDir()
	l := NewLoader(Options{OverrideSettings: Settings{MaxRefDepth: 1}})
	missing := filepath.Join(dir, "missing.yaml")
	if err := applyEdits(t, missing); err != nil {
		t.Fatalf("empty batch: %v", err)
	}
	if err := applyEdits(t, missing, Edit{Value: "bad"}); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file: %v", err)
	}
	for _, tc := range []struct{ body, diagnostic string }{
		{"name: {$ref: missing.yaml}", "missing.yaml"},
		{"name: {$ref: false}", "$ref"},
		{"name: {$ref: app.yaml}", "cycle"},
	} {
		path := writeFile(t, fileFixture{dir: dir, name: "app.yaml", body: tc.body})
		owner, keys, err := l.ResolveEdit(t.Context(), path, []string{"name"})
		if err == nil || owner != "" || keys != nil || !strings.Contains(err.Error(), tc.diagnostic) {
			t.Errorf("resolved %s to %q %v, %v", tc.body, owner, keys, err)
		}
	}
}

func TestEndToEndEditChainSafety(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, fileFixture{dir: dir, name: "app.yaml", body: "flow: {$ref: nested/flow.json}\n"})
	writeFile(t, fileFixture{dir: dir, name: "nested/flow.json", body: `{"build":{"$ref":"../app.yaml"}}`})
	for _, tc := range []struct {
		limit int
		cause error
	}{{DefaultMaxRefDepth, ErrRefCycle}, {-1, ErrRefDepth}} {
		l := NewLoader(Options{OverrideSettings: Settings{MaxRefDepth: tc.limit}})
		_, readErr := l.ReadTree(t.Context(), path)
		owner, keys, editErr := l.ResolveEdit(t.Context(), path, []string{"flow", "build"})
		if owner != "" || keys != nil || !errors.Is(editErr, tc.cause) || !errors.Is(readErr, tc.cause) || editErr.Error() != readErr.Error() {
			t.Fatalf("read returned %v, edit resolved to %q %q, %v", readErr, owner, keys, editErr)
		}
	}
	writeFile(t, fileFixture{dir: dir, name: "nested/flow.json", body: `{"build":{"$ref":"tasks.yaml"}}`})
	target := writeFile(t, fileFixture{dir: dir, name: "nested/tasks.yaml", body: "[test]\n"})
	l := NewLoader(Options{OverrideSettings: Settings{MaxRefDepth: 1}})
	if owner, keys, err := l.ResolveEdit(t.Context(), path, []string{"flow", "build"}); !errors.Is(err, ErrRefDepth) || owner != "" || keys != nil {
		t.Fatalf("depth limit ignored: %q, %q, %v", owner, keys, err)
	}
	l = NewLoader(Options{OverrideSettings: Settings{MaxRefDepth: 2}})
	if owner, keys, err := l.ResolveEdit(t.Context(), path, []string{"flow", "build"}); err != nil || owner != target || len(keys) != 0 {
		t.Fatalf("at depth limit: %q, %q, %v", owner, keys, err)
	}
}

func TestEndToEndAmbiguousNumericOwner(t *testing.T) {
	dir := t.TempDir()
	root := writeFile(t, fileFixture{dir: dir, name: "app.yaml", body: "areas:\n  0x2a: {$ref: first.yaml}\n  '42': {$ref: second.yaml}\n"})
	for _, name := range []string{"first.yaml", "second.yaml"} {
		writeFile(t, fileFixture{dir: dir, name: name, body: "path: app\n"})
	}
	keys := []string{"areas", "42", "path"}
	if target, _, err := resolveEdit(t, root, keys); !errors.Is(err, ErrFoldCollision) {
		t.Errorf("ambiguous owner resolved to %q, %v", target, err)
	}
	if err := applyEdits(t, root, Edit{KeyPath: keys, Value: "new"}); !errors.Is(err, ErrFoldCollision) {
		t.Errorf("ambiguous edit returned %v", err)
	}
}

func TestEndToEndDuplicateReferenceOwners(t *testing.T) {
	for _, tc := range []struct {
		name, body, key string
	}{
		{"duplicate.json", `{"db":{"$ref":"a.json"},"db":{"$ref":"b.json"}}`, "db"},
		{"same.json", `{"db":{"$ref":"a.json","$ref":"b.json"}}`, "db"},
		{"case.json", `{"db":{"$REF":"a.json","$ref":"b.json"}}`, "db"},
		{"different.json", `{"db":{},"DB2":{"$ref":"a.json"},"DB2":{"$ref":"b.json"}}`, "db2"},
		{"escaped.json", `{"db":{"$ref":"a.json","$r\u0065f":"b.json"}}`, "db"},
		{"selector.json", `{"db":{"$ref":[{"if":"true","then":"a.json","then":"b.json"}]}}`, "db"},
		{"numeric.yaml", "42: {$ref: a.json}\n0x2a: {$ref: b.json}\n", "42"},
		{"merged.yaml", "defaults: &source {42: {$ref: a.json}, 0x2a: {$ref: b.json}}\n<<: [*source]\n", "42"},
		{"stream.yaml", "db: {$ref: a.json}\n---\ndb: {$ref: b.json}\n", "db"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			root := writeFile(t, fileFixture{dir: dir, name: tc.name, body: tc.body})
			for _, name := range []string{"a.json", "b.json"} {
				writeFile(t, fileFixture{dir: dir, name: name, body: `{"port":80}`})
			}
			for _, opts := range []Options{{}, Default()} {
				opts.Dependencies.Condition = ConditionFunc(func(context.Context, string, string) (bool, error) {
					t.Fatal("ran a condition before checking for duplicate keys")
					return false, nil
				})
				l := NewLoader(opts)
				target, keys, err := l.ResolveEdit(t.Context(), root, []string{tc.key, "port"})
				if err == nil || target != "" || keys != nil {
					t.Fatalf("ambiguous owner resolved to %q %q, %v", target, keys, err)
				}
				if tc.name != "stream.yaml" && !errors.Is(err, ErrFoldCollision) {
					t.Fatalf("unexpected error: %v", err)
				}
			}
		})
	}
}

func TestEndToEndYAMLKeyAlias(t *testing.T) {
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.yaml", body: "key: &alias name\n*alias: initial\n"})
	if err := applyEdits(t, path, Edit{KeyPath: []string{"name"}, Value: "updated"}); err != nil {
		t.Fatal(err)
	}
	tree, err := readTree(t, path)
	if err != nil || tree.Root["name"] != "updated" || len(tree.Root) != 2 {
		t.Fatalf("edited alias returned %v, %v", tree, err)
	}
	if err := applyEdits(t, path, Edit{KeyPath: []string{"alias"}, Value: "other"}); err != nil {
		t.Fatal(err)
	}
	tree, err = readTree(t, path)
	if err != nil || tree.Root["name"] != "updated" || tree.Root["alias"] != "other" {
		t.Fatalf("edited alias label returned %v, %v", tree, err)
	}
}

func TestEndToEndLiteralKeyConflictsWithYAMLNumber(t *testing.T) {
	const original = "0x2a: first\n"
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.yaml", body: original})
	err := applyEdits(t, path, Edit{KeyPath: []string{"0x2a"}, Value: "second"})
	if !errors.Is(err, ErrFoldCollision) || readBack(t, path) != original {
		t.Fatalf("literal insertion changed a numeric key: %v", err)
	}
	if _, err := os.Stat(path + BackupSuffix); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected backup status: %v", err)
	}
}

func TestEndToEndReferencedAliasesAndSelectors(t *testing.T) {
	dir := t.TempDir()
	target := writeFile(t, fileFixture{dir: dir, name: "live.json", body: `{"port":80}`})
	for _, tc := range []struct{ name, body string }{
		{"alias.yml", "defaults: &source {$ref: live.json}\ndb: *source\n"},
		{"inherited.yml", "defaults: &source {$ref: live.json}\ndb: {<<: *source}\n"},
		{"selector.json", `{"db":{"$ref":[{"if":"true","then":["live.json"],"else":"other.json"}]}}`},
	} {
		path := writeFile(t, fileFixture{dir: dir, name: tc.name, body: tc.body})
		keys := []string{"db", "port"}
		var reads []string
		l := NewLoader(Options{
			Dependencies: Dependencies{
				Condition: ConditionFunc(func(context.Context, string, string) (bool, error) { return true, nil }),
				ReadFile: func(file string) ([]byte, error) {
					reads = append(reads, file)
					return os.ReadFile(file)
				},
			},
		})
		owner, rest, err := l.ResolveEdit(t.Context(), path, keys)
		if err != nil || owner != target || !slices.Equal(rest, []string{"port"}) || !slices.Equal(keys, []string{"db", "port"}) || !slices.Equal(reads, []string{path, target}) {
			t.Fatalf("%s resolved %q to %q %q after reading %q, %v", tc.name, keys, owner, rest, reads, err)
		}
	}
}

func TestEndToEndCustomEditSource(t *testing.T) {
	for _, ext := range []string{".yaml", ".json"} {
		dir := t.TempDir()
		path := writeFile(t, fileFixture{dir: dir, name: "app" + ext, body: "[db.ini"})
		target := writeFile(t, fileFixture{dir: dir, name: "db.ini", body: "port=80"})
		l := NewLoader(Options{
			Dependencies: Dependencies{
				Formats: map[string]Unmarshal{
					ext: func(body []byte) (any, error) {
						return map[string]any{"db": map[string]any{"$ref": strings.TrimPrefix(string(body), "[")}}, nil
					},
					".ini": func([]byte) (any, error) { return map[string]any{"port": 80}, nil },
				},
			},
		})
		tree, err := l.ReadTree(t.Context(), path)
		if err != nil || !slices.Equal(tree.Files, []string{path, target}) {
			t.Fatalf("read %s: %v, %v", ext, tree, err)
		}
		owner, rest, err := l.ResolveEdit(t.Context(), path, []string{"db", "port"})
		if err != nil || owner != target || !slices.Equal(rest, []string{"port"}) {
			t.Errorf("%s owner %q, %q, %v", ext, owner, rest, err)
		}
	}
}

func TestEndToEndReferencePathFallback(t *testing.T) {
	dir := t.TempDir()
	target := writeFile(t, fileFixture{dir: dir, name: "db.json", body: `{"port":80}`})
	for _, tc := range []struct {
		body string
		path []string
	}{
		{`{"DB":{"$ref":"db.json"},"other":"db"}`, []string{"db", "port"}},
		{`{"d\u0062":{"$ref":"db.json"}}`, []string{"db", "port"}},
		{`{"a":{"b":{"c":{"d":{"e":{"$ref":"db.json"}}}}}}`, []string{"a", "b", "c", "d", "e", "port"}},
		{`{"db":{"$ref":"db.json"},"nested":{"db":"local"}}`, []string{"db", "port"}},
	} {
		path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: tc.body})
		owner, rest, err := resolveEdit(t, path, tc.path)
		if err != nil || owner != target || !slices.Equal(rest, []string{"port"}) {
			t.Fatalf("%s resolved to %q, %q, %v", tc.body, owner, rest, err)
		}
	}
}

func TestEndToEndYAMLEditTargets(t *testing.T) {
	dir := t.TempDir()
	root := writeFile(t, fileFixture{dir: dir, name: "root.yml", body: "tags: {$ref: tags.yaml}\n"})
	for _, body := range []string{"", "# pending\n", "null\n", "one\n", "[one, two]\n"} {
		target := writeFile(t, fileFixture{dir: dir, name: "tags.yaml", body: body})
		owner, rest, err := resolveEdit(t, root, []string{"tags"})
		if err != nil || owner != target || len(rest) != 0 {
			t.Fatalf("whole document %q resolved to %q, %q, %v", body, owner, rest, err)
		}
	}
}
