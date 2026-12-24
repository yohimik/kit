package config

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestEndToEndLayeredDeployment(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, fileFixture{dir: dir, name: "app.yaml", body: `
name: default
strict: true
tags: [file]
concurrency: 2
flow: disabled
hooks:
  url: example
  retries: 3
  enabled: 1
areas:
  archived: null
  service:
    path: app
`})
	t.Setenv("KIT_DEPLOY_CONCURRENCY", "1,0x10,3")
	t.Setenv("KIT_DEPLOY_STRICT", "false")
	t.Setenv("KIT_DEPLOY_FLOW_BUILD", "lint,test")
	t.Setenv("KIT_DEPLOY_UNUSED", "private-value")
	rec := newRecorder(LevelTrace)
	l := NewLoader(Options{Dependencies: Dependencies{Logger: rec}})
	binding := EnvBinding{
		OverrideSettings: EnvBindingSettings{Prefix: "KIT_DEPLOY_", Keys: []string{"concurrency", "strict", "flow.build"}},
	}
	base := Overrides{"name": "command", "tags": []string{"a,b", "c"}}
	flags := MergeOverrides(base, Overrides{"name": "release", "quiet": false})
	values, files, err := l.ReadSettings(t.Context(), path, Sources{Environment: binding, Flags: flags})
	if err != nil || !slices.Equal(files, []string{path}) || base["name"] != "command" {
		t.Fatalf("layers %v, %v, %v", values, files, err)
	}
	var cfg appConfig
	if err := l.Decode(t.Context(), values, "app", appFields(&cfg)); err != nil {
		t.Fatal(err)
	}
	if cfg.Name != "release" || cfg.Strict || cfg.Quiet == nil || *cfg.Quiet || cfg.Verbose != nil || !slices.Equal(cfg.Concurrency, []int{1, 16, 3}) ||
		!slices.Equal(cfg.Tags, []string{"a,b", "c"}) || cfg.Flow == nil || !slices.Equal(cfg.Flow.Build, []string{"lint", "test"}) {
		t.Fatalf("wrong precedence: %+v", cfg)
	}
	if len(cfg.Hooks) != 1 || cfg.Hooks[0].Retries != 3 || cfg.Hooks[0].Enabled == nil || !*cfg.Hooks[0].Enabled {
		t.Fatalf("hook defaults: %+v", cfg.Hooks)
	}
	if archived, ok := cfg.Areas["archived"]; !ok || archived.Path != nil || !slices.Equal(cfg.Areas["service"].Path, []string{"app"}) {
		t.Fatalf("area defaults: %+v", cfg.Areas)
	}
	for _, event := range []string{EventEnvBind, EventEnvUnmatched, EventOverridesApplied, EventDecodeDone} {
		if !rec.isRecorded(event) {
			t.Errorf("missing %s from %v", event, rec.events())
		}
	}
	for _, entry := range rec.lines {
		for _, field := range entry.fields {
			if strings.Contains(fmt.Sprint(field.Value()), "private-value") {
				t.Fatal("diagnostics exposed an environment value")
			}
		}
	}
}

func TestEndToEndDecodeFormats(t *testing.T) {
	for _, tc := range []struct {
		name, body  string
		flags       Overrides
		concurrency []int
		tags        []string
		strict      bool
	}{
		{"numbers.json", `{"concurrency":4,"tags":123,"strict":0}`, nil, []int{4}, []string{"123"}, false},
		{"scalars.yaml", `{concurrency: [null, 2, true, false, ""], tags: [null, 1, true, ok], strict: 1}`, nil, []int{0, 2, 1, 0, 0}, []string{"", "1", "true", "ok"}, true},
		{"service.toml", "concurrency=[1, 2]\ntags=[1, 2]\nstrict=1", nil, []int{1, 2}, []string{"1", "2"}, true},
		{"reset.yaml", "strict: true\ntags: [old]", Overrides{"strict": "", "tags": "", "concurrency": []string{"2", "3"}}, []int{2, 3}, []string{}, false},
		{"defaults.json", `{"tags":["a"],"strict":null}`, Overrides{"concurrency": 0}, []int{0}, []string{"a"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeFile(t, fileFixture{dir: t.TempDir(), name: tc.name, body: tc.body})
			l := NewLoader(Options{})
			flags := MergeOverrides(Overrides{"logLevel": "info"}, tc.flags)
			values, _, err := l.ReadSettings(t.Context(), path, Sources{Flags: flags})
			if err != nil {
				t.Fatal(err)
			}
			cfg := appConfig{Strict: true}
			if err := l.Decode(t.Context(), values, "", appFields(&cfg)); err != nil {
				t.Fatal(err)
			}
			if cfg.LogLevel != "info" || cfg.Strict != tc.strict || cfg.Tags == nil || !slices.Equal(cfg.Tags, tc.tags) || !slices.Equal(cfg.Concurrency, tc.concurrency) {
				t.Fatalf("unexpected settings %+v", cfg)
			}
		})
	}
}

func TestEndToEndDecodeInvalidFields(t *testing.T) {
	rec := newRecorder(LevelDebug)
	l := NewLoader(Options{Dependencies: Dependencies{Logger: rec}})
	dir := t.TempDir()
	for _, tc := range []struct {
		body, at string
		cause    error
	}{
		{`{"name":[1]}`, "name", nil},
		{`{"strict":"invalid"}`, "strict", nil},
		{`{"quiet":[]}`, "quiet", nil},
		{`{"flow":{"build":[true,{}]}}`, "flow.build[1]", nil},
		{`{"flow":"invalid"}`, "flow", nil},
		{`{"tags":{"a":1}}`, "tags", nil},
		{`{"concurrency":1.5}`, "concurrency", nil},
		{`{"concurrency":"1,broken"}`, "concurrency[1]", nil},
		{`{"concurrency":[{}]}`, "concurrency[0]", nil},
		{`{"custom":false}`, "custom", nil},
		{`{"env":[]}`, "env", nil},
		{`{"env":{"A":[]}}`, "env.A", nil},
		{`{"env":{"PORT":"0","port":"1"}}`, "env", ErrFoldCollision},
		{`{"areas":"prod"}`, "areas", nil},
		{`{"areas":{"S":null,"ſ":null}}`, "areas", ErrFoldCollision},
		{`{"areas":{"prod":{"invalid":true}}}`, "areas.prod.invalid", ErrUnknownKey},
		{`{"hooks":0}`, "hooks", nil},
		{`{"hooks":[null,{"retries":"bad"}]}`, "hooks[1].retries", nil},
		{`{"name":"one","Name":"two"}`, "name", ErrFoldCollision},
		{`{"env":{"a":1,"b":2,"c":3,"d":4,"e":5,"f":6,"g":7,"Σ":8,"ς":9}}`, "env", ErrFoldCollision},
	} {
		path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: tc.body})
		tree, err := l.ReadTree(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		cfg := appConfig{Concurrency: []int{8}, Tags: []string{"old"}, Hooks: []hookConfig{{URL: "old"}}}
		err = l.Decode(t.Context(), tree.Settings(l, nil), "", appFields(&cfg))
		if err == nil || !strings.Contains(err.Error(), tc.at) || (tc.cause != nil && !errors.Is(err, tc.cause)) {
			t.Errorf("decoded %s: %v, want %s", tc.body, err, tc.at)
		}
		if !slices.Equal(cfg.Concurrency, []int{8}) || !slices.Equal(cfg.Tags, []string{"old"}) || len(cfg.Hooks) != 1 || cfg.Hooks[0].URL != "old" {
			t.Errorf("failed field replaced prior value: %+v", cfg)
		}
	}
	line, ok := rec.first(EventDecodeFailed)
	field := line.fields["error"]
	if !ok || field.Kind() != KindError || field.Cause() == nil || field.Value() != field.Cause() || line.level.String() != "debug" {
		t.Fatalf("decode diagnostic %+v", line)
	}
}

func TestEndToEndCustomEnvironmentBindings(t *testing.T) {
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.json", body: `{"feature":false,"log":{"level":"info"}}`})
	l := NewLoader(Options{OverrideSettings: Settings{KeyDelim: "::"}})
	env := EnvBinding{
		OverrideSettings: EnvBindingSettings{Prefix: "APP_", KeyDelim: "::", Keys: []string{"log::level", "région-code"}},
		Dependencies:     EnvBindingDependencies{Environ: []string{"malformed", "APP_LOG_LEVEL=debug", "APP_RÉGION_CODE=eu"}},
	}
	values, _, err := l.ReadSettings(t.Context(), path, Sources{Environment: env})
	if err != nil || values["log"].(map[string]any)["level"] != "debug" || values["région-code"] != "eu" {
		t.Fatalf("unexpected mapping %v, %v", values, err)
	}
	env.OverrideSettings.Keys = []string{"log::level", "log-level"}
	values, files, err := l.ReadSettings(t.Context(), path, Sources{Environment: env})
	if err == nil || !strings.Contains(err.Error(), "APP_LOG_LEVEL") || values != nil || files != nil {
		t.Fatalf("ambiguous binding: %v, %v, %v", values, files, err)
	}
	for _, keys := range [][]string{{"first"}, {"first", "second"}} {
		ctx, cancel := context.WithCancel(t.Context())
		env.OverrideSettings.Keys = keys
		env.Dependencies.Bind = func(prefix, key string) string { cancel(); return EnvVarName(prefix, key, ".") }
		_, _, err := l.ReadSettings(ctx, path, Sources{Environment: env})
		cancel()
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("binding canceled for %v: %v", keys, err)
		}
		if err := l.Decode(ctx, values, "", Fields{}); !errors.Is(err, context.Canceled) {
			t.Fatalf("decode after cancellation: %v", err)
		}
	}
}

func TestEndToEndCustomParserIsolation(t *testing.T) {
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.custom", body: "staging"})
	shared := map[any]any{
		1: "numeric", "1": "string", true: "boolean", "other": "field",
	}
	original := map[string]any{"custom": shared, "tags": []string{"release"}, "hooks": []any{map[string]any{"url": "local"}}}
	l := NewLoader(Options{
		Dependencies: Dependencies{
			Formats: map[string]Unmarshal{"": func(data []byte) (any, error) {
				if string(data) != "staging" {
					t.Fatalf("wrong input %q", data)
				}
				return original, nil
			}},
		},
	})
	tree, err := l.ReadTree(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	tree.Root["tags"].([]string)[0] = "draft"
	tree.Root["custom"].(map[string]any)["1"] = "changed"
	next, err := l.ReadTree(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	var cfg appConfig
	var extra string
	fields := Merge(appFields(&cfg), Fields{"region": String(&extra)})
	if err := l.Decode(t.Context(), next.Settings(l, Overrides{"region": "west"}), "", fields); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"1": "string", "true": "boolean", "other": "field"}
	if !maps.Equal(cfg.Custom, want) || !slices.Equal(cfg.Tags, []string{"release"}) || extra != "west" {
		t.Fatalf("shared parser state changed: %+v, %s", cfg, extra)
	}
}

func TestEndToEndNonASCIIKeys(t *testing.T) {
	dir := t.TempDir()
	l := NewLoader(Options{})
	read := func(body string) map[string]any {
		t.Helper()
		settings, _, err := l.ReadSettings(t.Context(), writeFile(t, fileFixture{dir: dir, name: "app.json", body: body}), Sources{})
		if err != nil {
			t.Fatal(err)
		}
		return settings
	}
	var sigma, chinese, dotless, dotted, kelvin string
	fields := Fields{"σ": String(&sigma), "中文": String(&chinese), "ı": String(&dotless), "i": String(&dotted), "k": String(&kelvin)}
	if err := DecodeObject(read(`{"Σ":"sigma","中文":"zh","ı":"dotless","i":"dotted","K":"kelvin"}`), "", fields); err != nil {
		t.Fatal(err)
	}
	if sigma != "sigma" || chinese != "zh" || dotless != "dotless" || dotted != "dotted" || kelvin != "kelvin" {
		t.Fatalf("decoded %q %q %q %q %q", sigma, chinese, dotless, dotted, kelvin)
	}
	if err := DecodeObject(read(`{"ς":"final","\u212a":"sign"}`), "", fields); err != nil || sigma != "final" || kelvin != "sign" {
		t.Fatalf("final sigma and Kelvin sign decoded to %q %q, %v", sigma, kelvin, err)
	}
	for _, body := range []string{`{"Σ":"1","σ":"2"}`, `{"σ":"1","ς":"2"}`, `{"K":"1","k":"2"}`} {
		if err := DecodeObject(read(body), "", fields); !errors.Is(err, ErrFoldCollision) {
			t.Errorf("%s decoded with %v", body, err)
		}
	}
	var cfg appConfig
	body := `{"env":{"a":"1","b":"2","c":"3","d":"4","e":"5","f":"6","g":"7","Σ":"8","ı":"9","i":"10"}}`
	if err := DecodeObject(read(body), "", appFields(&cfg)); err != nil || len(cfg.Env) != 10 || cfg.Env["Σ"] != "8" || cfg.Env["ı"] != "9" {
		t.Fatalf("wide object decoded to %v, %v", cfg.Env, err)
	}
}
