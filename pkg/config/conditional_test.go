package config

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func requireShell(t testing.TB) {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("these fixtures require a POSIX sh on PATH")
	}
}

func TestEndToEndConditionalReferences(t *testing.T) {
	requireShell(t)
	dir := t.TempDir()
	write := func(name, body string) string {
		return writeFile(t, fileFixture{dir: dir, name: name, body: body})
	}
	base := write("shared/base.json", `{"name":"base","strict":true}`)
	live := write("shared/live.toml", "name = 'live'\n")
	local := write("shared/local.yaml", "name: local\n")
	stage := write("shared/stage.json", `{"name":"stage"}`)
	empty := write("shared/empty.json", `{"name":"empty"}`)
	write("cfg/ready", "ok\n")
	path := write("cfg/app.yaml", `$ref:
  if: |
    test -f ready || exit 3
    [ "$KIT_STAGE" = production ]
  then: [../shared/base.json, ../shared/live.toml]
  elif:
    - if: '[ "$KIT_STAGE" = staging ]'
      then: ../shared/stage.json
    - if: '[ "${KIT_STAGE+set}" = set ] && [ -z "$KIT_STAGE" ]'
      then: ../shared/empty.json
  else: ../shared/local.yaml
logLevel: info
`)
	for _, tc := range []struct {
		value string
		isSet bool
		want  string
		files []string
	}{
		{"production", true, "live", []string{path, base, live}},
		{"staging", true, "stage", []string{path, stage}},
		{"", true, "empty", []string{path, empty}},
		{"", false, "local", []string{path, local}},
		{"PRODUCTION", true, "local", []string{path, local}},
	} {
		env := []string{}
		if tc.isSet {
			env = append(env, "KIT_STAGE="+tc.value)
		}
		var loader Loaderx = NewLoader(Options{Dependencies: Dependencies{Condition: Shell{Env: env}}})
		tree, err := loader.ReadTree(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		values := tree.Settings(loader, nil)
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
	}
}

func TestEndToEndConditionalRefListAndEdit(t *testing.T) {
	dir := t.TempDir()
	base := writeFile(t, fileFixture{dir: dir, name: "base.json", body: `{"name":"base"}`})
	chosen := writeFile(t, fileFixture{dir: dir, name: "chosen.json", body: `{"name":"chosen"}`})
	path := writeFile(t, fileFixture{dir: dir, name: "app.toml", body: `"$include" = ["base.json", {if = "choose", then = "chosen.json"}]`})
	var calls []string
	evaluate := ConditionFunc(func(ctx context.Context, script, folder string) (bool, error) {
		if ctx == nil || folder != dir {
			t.Fatalf("condition context %v, directory %q", ctx, folder)
		}
		calls = append(calls, script)
		return script == "choose", nil
	})
	loader := NewLoader(Options{
		OverrideSettings: Settings{RefKey: "$include"},
		Dependencies:     Dependencies{Condition: evaluate},
	})
	tree, err := loader.ReadTree(t.Context(), path)
	if err != nil || tree.Root["name"] != "chosen" || !slices.Equal(tree.Files, []string{path, base, chosen}) {
		t.Fatalf("unexpected selection %v, %v", tree, err)
	}
	nested := writeFile(t, fileFixture{dir: dir, name: "nested.json", body: `{"app":{"$include":{"if":"skip","then":"missing.json","elif":[{"if":"choose","then":"chosen.json"},{"if":"unreachable","then":"never.json"}]},"local":true}}`})
	if file, _, err := loader.ResolveEdit(t.Context(), nested, []string{"app", "local"}); err != nil || file != nested || !slices.Equal(calls, []string{"choose"}) {
		t.Fatalf("local edit resolved to %s after %v, %v", file, calls, err)
	}
	file, key, err := loader.ResolveEdit(t.Context(), nested, []string{"app", "name"})
	if err != nil || file != chosen || !slices.Equal(calls, []string{"choose", "skip", "choose"}) {
		t.Fatalf("resolved to %s after %v, %v", file, calls, err)
	}
	if err := ApplyEdits(t.Context(), file, []Edit{{KeyPath: key, Value: "new"}}); err != nil {
		t.Fatal(err)
	}
	values, err := loader.ReadTree(t.Context(), nested)
	if err != nil || values.Root["app"].(map[string]any)["name"] != "new" {
		t.Fatalf("edit missing %v, %v", values, err)
	}
}

func TestEndToEndInvalidConditionalRefs(t *testing.T) {
	loader := NewLoader(Options{
		Dependencies: Dependencies{
			Condition: ConditionFunc(func(context.Context, string, string) (bool, error) {
				t.Fatal("invalid selector ran a command")
				return false, nil
			}),
		},
	})
	dir := t.TempDir()
	for _, raw := range []string{
		`{}`,
		`{"env":"STAGE","cases":{"dev":"dev.json"},"default":"default.json"}`,
		`{"if":" ","then":"a"}`,
		`{"if":"secret","then":"a","unknown":1}`,
		`{"if":"secret","then":false}`,
		`{"if":"secret","then":"a","else":[]}`,
		`{"if":"secret","then":"a","elif":{}}`,
		`{"if":"secret","then":"a","elif":[false]}`,
		`{"if":"secret","then":"a","elif":[{"if":"later","then":["valid"," "]}]}`,
		`[{"if":"secret","then":"a"},{"if":"later","then":null}]`,
		`[{"if":"secret","then":"a"},false]`,
	} {
		path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"app":{"$ref":` + raw + `}}`})
		_, err := loader.ReadTree(t.Context(), path)
		var key *KeyError
		if !errors.Is(err, ErrRefTarget) || !errors.As(err, &key) || key.Key != "app" || strings.Contains(err.Error(), "secret") {
			t.Fatalf("invalid selector %s produced %v", raw, err)
		}
	}
}

func TestEndToEndConditionFailures(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, fileFixture{dir: dir, name: "loop.json", body: `{"$ref":{"if":"test","then":"loop.json"}}`})
	match := ConditionFunc(func(context.Context, string, string) (bool, error) { return true, nil })
	miss := ConditionFunc(func(context.Context, string, string) (bool, error) { return false, nil })
	for _, tc := range []struct {
		opts Options
		want error
	}{
		{Options{}, ErrRefTarget},
		{Options{Dependencies: Dependencies{Condition: ConditionFunc(nil)}}, ErrRefTarget},
		{Options{
			OverrideSettings: Settings{MaxRefDepth: -1},
			Dependencies:     Dependencies{Condition: match},
		}, ErrRefDepth},
		{Options{Dependencies: Dependencies{Condition: match}}, ErrRefCycle},
		{Options{Dependencies: Dependencies{Condition: miss}}, ErrRefTarget},
	} {
		l := NewLoader(tc.opts)
		if tree, err := l.ReadTree(nil, path); tree != nil || !errors.Is(err, tc.want) {
			t.Fatalf("read returned %v, %v, want %v", tree, err, tc.want)
		}
		if file, keys, err := l.ResolveEdit(t.Context(), path, []string{"name"}); file != "" || keys != nil || !errors.Is(err, tc.want) {
			t.Fatalf("edit returned %s %v, %v, want %v", file, keys, err, tc.want)
		}
	}
	for _, off := range []Conditionx{nil, ConditionFunc(nil)} {
		_, err := NewLoader(Options{Dependencies: Dependencies{Condition: off}}).ReadTree(t.Context(), path)
		if !errors.Is(err, ErrConditionsOff) || !strings.HasSuffix(err.Error(), "script conditions are turned off") ||
			strings.Contains(err.Error(), "Dependencies") {
			t.Fatalf("a loader without conditions returned %v", err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	l := NewLoader(Options{
		Dependencies: Dependencies{
			Condition: ConditionFunc(func(context.Context, string, string) (bool, error) { cancel(); return true, nil }),
		},
	})
	if _, err := l.ReadTree(ctx, path); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled selection: %v", err)
	}
}

func TestEndToEndShellErrors(t *testing.T) {
	requireShell(t)
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "fallback.json", body: `{"name":"wrong"}`})
	for _, tc := range []struct {
		script string
		shell  Shell
		cause  error
	}{
		{"echo secret >&2; exit 2", Shell{}, ErrRefTarget},
		{"if secret", Shell{}, ErrRefTarget},
		{"secret", Shell{Path: filepath.Join(dir, "missing-shell")}, ErrRefTarget},
		{"while :; do :; done", Shell{Timeout: 50 * time.Millisecond}, context.DeadlineExceeded},
	} {
		path := writeFile(t, fileFixture{dir: dir, name: "root.json", body: `{"$ref":{"if":"` + tc.script + `","then":"fallback.json","else":"fallback.json"}}`})
		l := NewLoader(Options{Dependencies: Dependencies{Condition: tc.shell}})
		tree, err := l.ReadTree(t.Context(), path)
		if tree != nil || !errors.Is(err, tc.cause) || strings.Contains(err.Error(), "secret") {
			t.Fatalf("unexpected script failure: %v, %v", tree, err)
		}
	}
}

type testOptions struct{}

func (testOptions) Options() Options { return Options{OverrideSettings: Settings{KeyDelim: "/"}} }

func TestEndToEndLayeredSettings(t *testing.T) {
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.json", body: `{"enabled":true,"Name":"file","server":{"port":80,"host":"file"},"tags":["file"]}`})
	var loader SettingsReaderx = NewLoader(Options{})
	env := EnvBinding{
		OverrideSettings: EnvBindingSettings{Prefix: "APP_", Keys: []string{"name", "server.port", "server.host", "enabled"}},
		Dependencies:     EnvBindingDependencies{Environ: []string{"APP_NAME=env", "APP_SERVER_PORT=81", "APP_ENABLED=false"}},
	}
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
	loader := NewLoader(Options{Dependencies: Dependencies{Logger: Nop()}})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	for _, tc := range []struct {
		path  string
		env   EnvBindingx
		cause error
	}{
		{"missing-file.json", nil, os.ErrNotExist},
		{"", EnvBinding{
			OverrideSettings: EnvBindingSettings{IsStrict: true},
			Dependencies:     EnvBindingDependencies{Environ: []string{"UNBOUND=secret"}},
		}, nil},
		{"", cancelBinding{cancel}, context.Canceled},
		{"", nil, context.Canceled},
	} {
		settings, files, err := loader.ReadSettings(ctx, tc.path, Sources{Environment: tc.env, Flags: Overrides{"enabled": true}})
		if err == nil || settings != nil || files != nil || (tc.cause != nil && !errors.Is(err, tc.cause)) || strings.Contains(err.Error(), "secret") {
			t.Fatalf("got partial result %v, %v or unexpected error %v", settings, files, err)
		}
	}
}

func TestEndToEndTrustedShellDiscovery(t *testing.T) {
	requireShell(t)
	t.Setenv("KIT_DEPLOYMENT", "release")
	dir := t.TempDir()
	path := writeFile(t, fileFixture{dir: dir, name: "app.yaml", body: `$ref:
  if: |
    printf '%s' ignored
    test "$KIT_DEPLOYMENT" = release
  then: live.json
  elif:
    - if: 'touch unreachable'
      then: missing.json
`})
	target := writeFile(t, fileFixture{dir: dir, name: "live.json", body: `{"name":"old"}`})
	l := NewLoader(Options{Dependencies: Dependencies{Condition: Shell{}}})
	found, err := l.ResolveTree(t.Context(), dir, Resolver{Names: []string{"app.yaml"}})
	if err != nil || found.Tree == nil || found.Tree.Root["name"] != "old" || !slices.Equal(found.Tree.Files, []string{path, target}) {
		t.Fatalf("discovery returned %+v, %v", found, err)
	}
	owner, rest, err := l.ResolveEdit(t.Context(), path, []string{"name"})
	if err != nil || owner != target || !slices.Equal(rest, []string{"name"}) {
		t.Fatalf("owner %q %q, %v", owner, rest, err)
	}
	if err := applyEdits(t, owner, Edit{KeyPath: rest, Value: "new"}); err != nil {
		t.Fatal(err)
	}
	values, files, err := l.ReadSettings(t.Context(), path, Sources{})
	if err != nil || values["name"] != "new" || !slices.Equal(files, found.Tree.Files) {
		t.Fatalf("reload: %v, %v, %v", values, files, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "unreachable")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ran a later elif: %v", err)
	}
}

func TestEndToEndShellCancellation(t *testing.T) {
	requireShell(t)
	dir := t.TempDir()
	path := writeFile(t, fileFixture{dir: dir, name: "root.json", body: `{"$ref":[{"if":"echo ready > started; while :; do :; done","then":"missing.json"}]}`})
	loader := NewLoader(Options{Dependencies: Dependencies{Condition: Shell{}}})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	finished := make(chan error, 1)
	go func() { _, err := loader.ReadTree(ctx, path); finished <- err }()
	for {
		if _, err := os.Stat(filepath.Join(dir, "started")); err == nil {
			break
		}
		select {
		case err := <-finished:
			t.Fatalf("condition exited before cancellation: %v", err)
		case <-time.After(5 * time.Millisecond):
		}
	}
	cancel()
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled shell returned %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancellation did not stop the condition")
	}
}

func TestEndToEndScriptDepthLimit(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"$ref":"next.json"}`})
	writeFile(t, fileFixture{dir: dir, name: "next.json", body: `{"$ref":{"if":"forbidden","then":"never.json"}}`})
	l := NewLoader(Options{
		OverrideSettings: Settings{MaxRefDepth: 1},
		Dependencies: Dependencies{
			Condition: ConditionFunc(func(context.Context, string, string) (bool, error) {
				t.Fatal("condition ran beyond the reference depth limit")
				return false, nil
			}),
		},
	})
	if _, err := l.ReadTree(t.Context(), path); !errors.Is(err, ErrRefDepth) {
		t.Fatalf("read: %v", err)
	}
	if _, _, err := l.ResolveEdit(t.Context(), path, []string{"name"}); !errors.Is(err, ErrRefDepth) {
		t.Fatalf("edit: %v", err)
	}
}

func TestEndToEndRepeatedConditionField(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, fileFixture{dir: dir, name: "root.json", body: `{"db":{"$ref":{"if":"first","i\u0066":"second","then":"live.json"}}}`})
	writeFile(t, fileFixture{dir: dir, name: "live.json", body: `{"port":80}`})
	calls := 0
	l := NewLoader(Options{
		Dependencies: Dependencies{
			Condition: ConditionFunc(func(context.Context, string, string) (bool, error) {
				calls++
				return true, nil
			}),
		},
	})
	if tree, err := l.ReadTree(t.Context(), path); !errors.Is(err, ErrFoldCollision) || tree != nil || calls != 0 {
		t.Errorf("read returned %v, %v after %d calls", tree, err, calls)
	}
	if owner, _, err := l.ResolveEdit(t.Context(), path, []string{"db", "port"}); !errors.Is(err, ErrFoldCollision) || owner != "" || calls != 0 {
		t.Errorf("edit returned %s, %v after %d calls", owner, err, calls)
	}
}

func TestEndToEndJSONConditionChecks(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "live.json", body: `{"port":80}`})
	writeFile(t, fileFixture{dir: dir, name: "other.json", body: `{"mode":"local"}`})
	for _, tc := range []struct {
		body      string
		duplicate bool
	}{
		{`{"a":{"$ref":"other.json"},"z":{"$ref":{"\u0069f":"one","i\u0066":"two","then":"live.json"}}}`, true},
		{`{"items":[{"x":1,"x":2}],"db":{"$ref":{"if":"ok","then":"live.json"}}}`, true},
		{`{"items":[{"url":"https://example.test"}],"db":{"$ref":{"if":"ok","then":"live.json"}}}`, false},
		{`{"db":{"\u0024re\u0066":{"if":"ok","then":"live.json"}}}`, false},
		{`{"items":[{"id":1},{"id":2}],"db":{"$ref":{"\u0069f":"ok","then":"live.json"}}}`, false},
	} {
		path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: tc.body})
		calls := 0
		l := NewLoader(Options{
			Dependencies: Dependencies{
				Condition: ConditionFunc(func(context.Context, string, string) (bool, error) {
					calls++
					return true, nil
				}),
			},
		})
		tree, err := l.ReadTree(t.Context(), path)
		if tc.duplicate {
			if tree != nil || !errors.Is(err, ErrFoldCollision) || calls != 0 {
				t.Fatalf("ambiguous %s ran %d conditions: %v, %v", tc.body, calls, tree, err)
			}
			continue
		}
		if err != nil || calls != 1 || tree.Root["db"].(map[string]any)["port"] != float64(80) {
			t.Fatalf("valid %s ran %d conditions: %v, %v", tc.body, calls, tree, err)
		}
	}
}

func TestEndToEndConditionCleanupErrorOnCancel(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"$ref":{"if":"test","then":"live.json","else":"fallback.json"}}`})
	cleanupErr := errors.New("condition cleanup failed")
	for _, failure := range []error{cleanupErr, errors.Join(context.Canceled, cleanupErr)} {
		ctx, cancel := context.WithCancel(t.Context())
		l := NewLoader(Options{
			Dependencies: Dependencies{
				Condition: ConditionFunc(func(context.Context, string, string) (bool, error) {
					cancel()
					return false, failure
				}),
			},
		})
		tree, err := l.ReadTree(ctx, path)
		cancel()
		if tree != nil || !errors.Is(err, context.Canceled) || !errors.Is(err, cleanupErr) {
			t.Fatalf("read returned %v, %v", tree, err)
		}
	}
}

var errOwnRefWording = errors.New("$ref must name another config file, or a list of them")

// An application keeps its own wording by replacing the cause and keeping the file and key.
func rewordConditionsOff(err error) error {
	var location *KeyError
	if !errors.Is(err, ErrConditionsOff) || !errors.As(err, &location) {
		return err
	}
	for inner := location; errors.As(location.Err, &inner); {
		location = inner
	}
	return &KeyError{File: location.File, Key: location.Key, Err: errOwnRefWording}
}

func TestEndToEndApplicationRewordsConditionsOff(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"server":{"$ref":"server.json"}}`})
	nested := writeFile(t, fileFixture{dir: dir, name: "server.json", body: `{"$ref":{"if":"true","then":"app.json"}}`})
	_, err := NewLoader(Options{}).ReadTree(t.Context(), path)
	reworded := rewordConditionsOff(err)
	want := nested + ": the document: " + errOwnRefWording.Error()
	if reworded.Error() != want || !errors.Is(reworded, errOwnRefWording) {
		t.Fatalf("reworded %q from %v, want %q", reworded, err, want)
	}
	missing := errors.New("unrelated")
	if rewordConditionsOff(missing) != missing || rewordConditionsOff(ErrConditionsOff) != ErrConditionsOff {
		t.Fatal("an unrelated error was reworded")
	}
}
