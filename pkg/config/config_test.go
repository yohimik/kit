package config

import (
	"errors"
	"os"
	"reflect"
	"testing"
)

func TestOptionsZeroValuesAreTheDefaults(t *testing.T) {
	got := NewLoader(Options{}).Options()
	if got.OverrideSettings.RefKey != DefaultRefKey || got.OverrideSettings.MaxRefDepth != DefaultMaxRefDepth ||
		got.OverrideSettings.KeyDelim != DefaultKeyDelim {
		t.Errorf("options = %#v", got)
	}
	if got.Dependencies.ReadFile == nil || len(got.Dependencies.Formats) != 4 {
		t.Errorf("options = %#v", got)
	}
	for _, ext := range []string{".json", ".yaml", ".yml", ".toml"} {
		if got.Dependencies.Formats[ext] == nil {
			t.Errorf("no parser for %s", ext)
		}
	}
}

func TestDefaultIsTheSameConfiguration(t *testing.T) {
	zero := NewLoader(Options{}).Options()
	full := NewLoader(Default()).Options()
	if zero.OverrideSettings.RefKey != full.OverrideSettings.RefKey || zero.OverrideSettings.MaxRefDepth != full.OverrideSettings.MaxRefDepth ||
		zero.OverrideSettings.KeyDelim != full.OverrideSettings.KeyDelim || len(zero.Dependencies.Formats) != len(full.Dependencies.Formats) {
		t.Errorf("Default() = %#v, want the same as Options{}: %#v", full, zero)
	}
}

func TestDefaultFormatsIsAFreshCopy(t *testing.T) {
	first := DefaultFormats()
	first[".ini"] = func([]byte) (any, error) { return nil, nil }
	if _, leaked := DefaultFormats()[".ini"]; leaked {
		t.Error("the table is shared")
	}
}

func TestNewLoaderCopiesTheOptions(t *testing.T) {
	opts := Options{OverrideSettings: Settings{RefKey: "$include"}}
	l := NewLoader(opts)
	opts.OverrideSettings.RefKey = "$other"
	if got := l.Options().OverrideSettings.RefKey; got != "$include" {
		t.Errorf("refKey = %q", got)
	}
}

func TestNegativeRefDepthIsAnAnswer(t *testing.T) {
	if got := NewLoader(Options{OverrideSettings: Settings{MaxRefDepth: -1}}).Options().OverrideSettings.MaxRefDepth; got != -1 {
		t.Errorf("maxRefDepth = %d", got)
	}
	if got := NewLoader(Options{OverrideSettings: Settings{MaxRefDepth: 0}}).Options().OverrideSettings.MaxRefDepth; got != DefaultMaxRefDepth {
		t.Errorf("maxRefDepth = %d, want the default", got)
	}
}

func TestErrorsRenderTheirParts(t *testing.T) {
	for _, tc := range []struct {
		err     error
		want    string
		unwraps error
	}{
		{newFileError("a.json", os.ErrNotExist),
			"cannot read a.json: file does not exist", os.ErrNotExist},
		{newKeyError("a.json", "env", ErrRefTarget),
			"a.json: env: $ref must name another config file, a list of files or a script condition", ErrRefTarget},
		{NewRefChainError(RefChainErrorOptions{
			OverrideSettings: RefChainErrorSettings{Chain: []string{"a (k)", "a"}},
			Dependencies:     RefChainErrorDependencies{Cause: ErrRefCycle},
		}),
			"$ref cycle: a (k) -> a; a file cannot reference itself, directly or through another", ErrRefCycle},
		{NewRefChainError(RefChainErrorOptions{
			OverrideSettings: RefChainErrorSettings{Chain: []string{"a (k)", "b"}, Depth: 32},
			Dependencies:     RefChainErrorDependencies{Cause: ErrRefDepth},
		}),
			"$ref nesting is more than 32 files deep: a (k) -> b", ErrRefDepth},
		{NewUnknownKeyError(UnknownKeyErrorOptions{OverrideSettings: UnknownKeyErrorSettings{Key: "a.b"}}), `unknown key "a.b"`, ErrUnknownKey},
		{newFoldCollisionError("env", "A", "a"),
			`env: keys "A" and "a" collide case-insensitively`, ErrFoldCollision},
		{NewNoConfigError(NoConfigErrorOptions{OverrideSettings: NoConfigErrorSettings{Dir: "/repo", Names: []string{"app.json", "app.yaml"}}}),
			"no config file found in /repo or any parent directory (tried app.json, app.yaml)", ErrNoConfig},
		{NewKeyError(KeyErrorOptions{OverrideSettings: KeyErrorSettings{File: "a.json", Key: "env"}}),
			"a.json: env: no cause was given", nil},
		{NewFileError(FileErrorOptions{OverrideSettings: FileErrorSettings{Path: "a.json"}}),
			"cannot read a.json: no cause was given", nil},
		{NewRefError(RefErrorOptions{OverrideSettings: RefErrorSettings{Target: "./a.json"}}),
			`$ref "./a.json": no cause was given`, nil},
		{Wants("flow.build", "a list of names"), "flow.build: wants a list of names", nil},
	} {
		if got := tc.err.Error(); got != tc.want {
			t.Errorf("Error() = %q, want %q", got, tc.want)
		}
		if tc.unwraps != nil && !errors.Is(tc.err, tc.unwraps) {
			t.Errorf("%v does not unwrap to %v", tc.err, tc.unwraps)
		}
	}
}

func TestUnmarshalersReturnTheDocument(t *testing.T) {
	for _, tc := range []struct {
		name string
		fn   Unmarshal
		in   string
		want any
	}{
		{"json object", unmarshalJSON, `{"a": "b"}`, map[string]any{"a": "b"}},
		{"json null", unmarshalJSON, `null`, nil},
		{"yaml object", unmarshalYAML, "a: b\n", map[string]any{"a": "b"}},
		{"yaml empty", unmarshalYAML, "", nil},
		{"toml table", unmarshalTOML, `a = "b"`, map[string]any{"a": "b"}},
		{"toml empty", unmarshalTOML, "", nil},
	} {
		got, err := tc.fn([]byte(tc.in))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if !reflect.DeepEqual(tc.want, got) {
			t.Errorf("%s = %#v, want %#v", tc.name, got, tc.want)
		}
	}
	for _, tc := range []struct {
		name string
		fn   Unmarshal
		in   string
	}{
		{"json", unmarshalJSON, "{"},
		{"yaml", unmarshalYAML, "a: [\n"},
		{"toml", unmarshalTOML, "a = = 1"},
	} {
		if _, err := tc.fn([]byte(tc.in)); err == nil {
			t.Errorf("%s: want an error", tc.name)
		}
	}
}

func TestNilLoaderOptionsUseDefaults(t *testing.T) {
	var loader *Loader
	settings := loader.Options().OverrideSettings
	if settings.RefKey != DefaultRefKey || settings.KeyDelim != DefaultKeyDelim || settings.MaxRefDepth != DefaultMaxRefDepth {
		t.Errorf("unexpected loader defaults: %+v", settings)
	}
}
