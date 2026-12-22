package config

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// decodeApp is the decode on its own, with no file behind it.
func decodeApp(src map[string]any) (*appConfig, error) {
	var cfg appConfig
	return &cfg, DecodeObject(src, "", appFields(&cfg))
}

func TestDecodeUnknownKeyIsRefusedByItsFullPath(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  map[string]any
		want string
	}{
		{"at the root", map[string]any{"nmae": "v"}, `unknown key "nmae"`},
		{"in a sub-object", map[string]any{"flow": map[string]any{"biuld": []any{}}},
			`unknown key "flow.biuld"`},
		{"in a named entry", map[string]any{"areas": map[string]any{"libs": map[string]any{"paht": "p"}}},
			`unknown key "areas.libs.paht"`},
		{"in a list element", map[string]any{"hooks": []any{map[string]any{"rul": "u"}}},
			`unknown key "hooks[0].rul"`},
		{"three levels down", map[string]any{"areas": map[string]any{
			"libs": map[string]any{"areas": map[string]any{"inner": map[string]any{"nope": 1}}}}},
			`unknown key "areas.libs.areas.inner.nope"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := decodeApp(tc.src)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if !errors.Is(err, ErrUnknownKey) {
				t.Errorf("err = %v, want ErrUnknownKey", err)
			}
		})
	}
}

func TestDecodeUnknownKeyWithNoValueStillErrors(t *testing.T) {
	_, err := decodeApp(map[string]any{"nmae": nil})
	if !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("err = %v, want ErrUnknownKey", err)
	}
}

func TestDecodeNilValueIsAKeyThatSaidNothing(t *testing.T) {
	cfg, err := decodeApp(map[string]any{"name": nil, "flow": nil, "quiet": nil})
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if cfg.Name != "" || cfg.Flow != nil || cfg.Quiet != nil {
		t.Errorf("cfg = %#v, want every field left alone", cfg)
	}
}

func TestDecodeFoldsFieldKeysAndKeepsEntryKeys(t *testing.T) {
	cfg, err := decodeApp(map[string]any{
		"LOGLEVEL": "warn",
		"Areas":    map[string]any{"MiXed": map[string]any{"Path": "p"}},
		"Env":      map[string]any{"PATH": "a", "home": "b"},
	})
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if cfg.LogLevel != "warn" {
		t.Errorf("logLevel = %q", cfg.LogLevel)
	}
	if _, ok := cfg.Areas["MiXed"]; !ok {
		t.Errorf("areas = %#v, want the name spelled as the file wrote it", cfg.Areas)
	}
	want := map[string]string{"PATH": "a", "home": "b"}
	if !reflect.DeepEqual(want, cfg.Env) {
		t.Errorf("env = %#v, want the case each name was written in: %#v", cfg.Env, want)
	}
}

func TestDecodeRefusesTwoSpellingsOfOneKey(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  map[string]any
		want string
	}{
		{"at the root", map[string]any{"name": "a", "Name": "b"},
			`the document: keys "Name" and "name" collide case-insensitively`},
		{"in a sub-object", map[string]any{"flow": map[string]any{"build": []any{}, "Build": []any{}}},
			`flow: keys "Build" and "build" collide case-insensitively`},
		{"in a map of entries", map[string]any{"areas": map[string]any{"libs": nil, "Libs": nil}},
			`areas: keys "Libs" and "libs" collide case-insensitively`},
		{"in a map of values", map[string]any{"env": map[string]any{"a": "1", "A": "2"}},
			`env: keys "A" and "a" collide case-insensitively`},
		{"Unicode aliases in a map of values", map[string]any{"env": map[string]any{"Σ": "1", "ς": "2"}},
			`env: keys "Σ" and "ς" collide case-insensitively`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := decodeApp(tc.src)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if !errors.Is(err, ErrFoldCollision) {
				t.Errorf("err = %v, want ErrFoldCollision", err)
			}
		})
	}
}

func TestDecodeKeepsDistinctUnicodeSimpleFoldNames(t *testing.T) {
	cfg, err := decodeApp(map[string]any{"env": map[string]any{"İ": "dotted", "i": "plain"}})
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got, want := cfg.Env["İ"], "dotted"; got != want {
		t.Errorf("env[İ] = %q, want %q", got, want)
	}
	if got, want := cfg.Env["i"], "plain"; got != want {
		t.Errorf("env[i] = %q, want %q", got, want)
	}
}

func TestDecodeFindsAKeyByItsLowerCaseName(t *testing.T) {
	for _, tc := range []struct{ table, spelling string }{
		{"μs", "μs"}, {"μs", "ΜS"}, {"μs", "µs"},
		{"ιον", "ιον"}, {"ιον", "ΙΟΝ"}, {"ιον", "ͅον"},
	} {
		var got string
		err := DecodeObject(map[string]any{tc.spelling: "v"}, "", Fields{tc.table: String(&got)})
		if err != nil || got != "v" {
			t.Errorf("table key %q, file key %q: got %q, err %v", tc.table, tc.spelling, got, err)
		}
	}
}

func TestDecodeRefusesTwoSpellingsInAWideObject(t *testing.T) {
	for _, size := range []int{2, foldScanKeyLimit, foldScanKeyLimit + 1, foldScanKeyLimit * 4} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			env := map[string]any{"dup": "a", "DUP": "b"}
			for i := len(env); i < size; i++ {
				env[fmt.Sprintf("k%02d", i)] = "v"
			}
			_, err := decodeApp(map[string]any{"env": env})
			want := `env: keys "DUP" and "dup" collide case-insensitively`
			if err == nil || err.Error() != want {
				t.Fatalf("err = %v, want %q", err, want)
			}
		})
	}
}

func TestDecodeReportsTheSameMistakeEveryTime(t *testing.T) {
	src := map[string]any{"aaa": 1, "zzz": 2, "mmm": 3}
	for i := 0; i < 50; i++ {
		_, err := decodeApp(src)
		if err == nil || err.Error() != `unknown key "aaa"` {
			t.Fatalf("run %d: err = %v", i, err)
		}
	}
	// And the collision check runs before any setter, so a file with both
	// mistakes reports the collision rather than whichever key sorted first.
	_, err := decodeApp(map[string]any{"Name": "a", "name": "b", "aaa": 1})
	if !errors.Is(err, ErrFoldCollision) {
		t.Fatalf("err = %v, want the collision first", err)
	}
}

func TestDecodeAllocatesAnObjectOnlyWhenTheFileWroteOne(t *testing.T) {
	cfg, err := decodeApp(settingsOf(map[string]any{
		"flow": map[string]any{},
	}, nil))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if cfg.Flow != nil {
		t.Errorf("flow = %#v, want nil: a bare {} says nothing", cfg.Flow)
	}

	cfg, err = decodeApp(settingsOf(map[string]any{
		"flow": map[string]any{"build": []any{"one"}},
	}, nil))
	if err != nil || cfg.Flow == nil {
		t.Fatalf("flow = %#v, err = %v", cfg.Flow, err)
	}
}

func TestDecodeWeakScalarsFillTypedFields(t *testing.T) {
	cfg, err := decodeApp(map[string]any{
		"name":        7,
		"loglevel":    true,
		"concurrency": "4",
		"quiet":       "true",
		"verbose":     1,
	})
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if cfg.Name != "7" || cfg.LogLevel != "true" {
		t.Errorf("cfg = %#v", cfg)
	}
	if !reflect.DeepEqual([]int{4}, cfg.Concurrency) {
		t.Errorf("concurrency = %#v", cfg.Concurrency)
	}
	if cfg.Quiet == nil || !*cfg.Quiet || cfg.Verbose == nil || !*cfg.Verbose {
		t.Errorf("quiet = %v, verbose = %v", cfg.Quiet, cfg.Verbose)
	}
}

func TestDecodeReadsEveryFormatsSpellingOfANumber(t *testing.T) {
	for _, val := range []any{4, int64(4), float64(4), "4"} {
		cfg, err := decodeApp(map[string]any{"hooks": []any{map[string]any{"retries": val}}})
		if err != nil {
			t.Fatalf("%T: %v", val, err)
		}
		if cfg.Hooks[0].Retries != 4 {
			t.Errorf("%T gave %d", val, cfg.Hooks[0].Retries)
		}
	}
	// A float carrying a fraction is refused rather than truncated.
	_, err := decodeApp(map[string]any{"hooks": []any{map[string]any{"retries": 2.5}}})
	if err == nil || !strings.Contains(err.Error(), "wants a whole number") {
		t.Fatalf("err = %v", err)
	}
}

func TestDecodeReadsEveryFormatsSpellingOfABoolean(t *testing.T) {
	for _, tc := range []struct {
		val  any
		want bool
	}{
		{true, true}, {false, false}, {"true", true}, {"yes", false},
		{1, true}, {0, false}, {int64(2), true}, {float64(0), false}, {"", false},
	} {
		cfg, err := decodeApp(map[string]any{"quiet": tc.val})
		if tc.val == "yes" {
			// "yes" is not one of the two spellings Go's parser takes.
			if err == nil || !strings.Contains(err.Error(), "wants true or false") {
				t.Errorf("%#v: err = %v", tc.val, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%#v: %v", tc.val, err)
		}
		if cfg.Quiet == nil || *cfg.Quiet != tc.want {
			t.Errorf("%#v gave %v, want %v", tc.val, cfg.Quiet, tc.want)
		}
	}
}

func TestDecodeLiftsALoneScalarIntoItsContainer(t *testing.T) {
	cfg, err := decodeApp(map[string]any{
		"tags":        "one,two",
		"shell":       "sh",
		"concurrency": "4,2",
		"hooks":       map[string]any{"url": "u"},
		"areas":       map[string]any{"libs": map[string]any{"path": "a,b"}},
	})
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if want := []string{"one", "two"}; !reflect.DeepEqual(want, cfg.Tags) {
		t.Errorf("tags = %#v", cfg.Tags)
	}
	if want := []string{"sh"}; !reflect.DeepEqual(want, cfg.Shell) {
		t.Errorf("shell = %#v", cfg.Shell)
	}
	if want := []int{4, 2}; !reflect.DeepEqual(want, cfg.Concurrency) {
		t.Errorf("concurrency = %#v", cfg.Concurrency)
	}
	if len(cfg.Hooks) != 1 || cfg.Hooks[0].URL != "u" {
		t.Errorf("hooks = %#v, want a lone object as the one-element list", cfg.Hooks)
	}
	if want := []string{"a,b"}; !reflect.DeepEqual(want, cfg.Areas["libs"].Path) {
		t.Errorf("path = %#v, want the comma kept: a setter decides its own shorthand", cfg.Areas["libs"].Path)
	}
}

func TestDecodeEmptyListsKeepTheirEmptiness(t *testing.T) {
	cfg, err := decodeApp(map[string]any{
		"tags":        "",
		"shell":       []any{},
		"concurrency": []any{},
		"hooks":       []any{},
	})
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	for name, got := range map[string]int{
		"tags": len(cfg.Tags), "shell": len(cfg.Shell),
		"concurrency": len(cfg.Concurrency), "hooks": len(cfg.Hooks),
	} {
		if got != 0 {
			t.Errorf("%s = %d, want empty", name, got)
		}
	}
	if cfg.Tags == nil || cfg.Shell == nil || cfg.Concurrency == nil || cfg.Hooks == nil {
		t.Errorf("cfg = %#v, want empty lists rather than absent ones", cfg)
	}
}

func TestDecodeRefusesAValueOfTheWrongShape(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  map[string]any
		want string
	}{
		{"an object where a name belongs", map[string]any{"name": map[string]any{}},
			"name: wants a string"},
		{"a list where a name belongs", map[string]any{"name": []any{"a"}},
			"name: wants a string"},
		{"a name where an object belongs", map[string]any{"flow": "b"},
			"flow: wants an object"},
		{"a name where a map of entries belongs", map[string]any{"areas": "b"},
			"areas: wants an object"},
		{"a name where a map of values belongs", map[string]any{"env": "b"},
			"env: wants an object"},
		{"a name where a free-form block belongs", map[string]any{"custom": "b"},
			"custom: wants an object"},
		{"a name where a list of objects belongs", map[string]any{"hooks": "b"},
			"hooks: wants an object or a list of objects"},
		{"an object inside a list of names", map[string]any{"tags": []any{map[string]any{}}},
			"tags[0]: wants a string"},
		{"a name where a number belongs", map[string]any{"concurrency": []any{"x"}},
			"concurrency[0]: wants a number"},
		{"an object where a number belongs", map[string]any{"hooks": []any{map[string]any{"retries": []any{}}}},
			"hooks[0].retries: wants a number"},
		{"an object where a flag belongs", map[string]any{"quiet": []any{}},
			"quiet: wants true or false"},
		{"a list where a value belongs", map[string]any{"env": map[string]any{"A": []any{}}},
			"env.A: wants a string"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := decodeApp(tc.src)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestDecodeAFreeFormBlockStopsTheRefusals(t *testing.T) {
	inner := map[string]any{"anything": 1, "A": 2, "a": 3}
	cfg, err := decodeApp(map[string]any{"custom": map[string]any{"owners": inner}})
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !reflect.DeepEqual(map[string]any{"owners": inner}, cfg.Custom) {
		t.Errorf("custom = %#v", cfg.Custom)
	}
	// It is a copy at its own level, so the caller's map is not the tree's.
	cfg.Custom["added"] = true
}

func TestDecodeAnEntryWithNoBodyIsStillAnEntry(t *testing.T) {
	cfg, err := decodeApp(map[string]any{
		"areas": map[string]any{"libs": nil},
		"hooks": []any{nil},
	})
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if _, ok := cfg.Areas["libs"]; !ok {
		t.Errorf("areas = %#v", cfg.Areas)
	}
	if len(cfg.Hooks) != 1 {
		t.Errorf("hooks = %#v", cfg.Hooks)
	}
}

func TestMergeFoldsASquashedTable(t *testing.T) {
	type outer struct {
		Name  string
		Inner flowConfig
	}
	var dst outer
	table := Merge(Fields{"name": String(&dst.Name)}, flowFields(&dst.Inner))
	if err := DecodeObject(map[string]any{"name": "n", "build": []any{"b"}}, "", table); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if dst.Name != "n" || !reflect.DeepEqual([]string{"b"}, dst.Inner.Build) {
		t.Errorf("dst = %#v", dst)
	}
}

func TestKeyPathAndIndexPath(t *testing.T) {
	if got := KeyPath("", "a"); got != "a" {
		t.Errorf("KeyPath = %q", got)
	}
	if got := KeyPath("a", "b"); got != "a.b" {
		t.Errorf("KeyPath = %q", got)
	}
	if got := IndexPath("a", 2); got != "a[2]" {
		t.Errorf("IndexPath = %q", got)
	}
}

func TestDecodeObjectNeedsAnObject(t *testing.T) {
	err := DecodeObject([]any{"a"}, "", Fields{})
	if err == nil || err.Error() != ": wants an object" {
		t.Fatalf("err = %v", err)
	}
	err = DecodeObject("x", "flow", Fields{})
	if err == nil || err.Error() != "flow: wants an object" {
		t.Fatalf("err = %v", err)
	}
}

func TestWeakIntPlatformBounds(t *testing.T) {
	for _, value := range []any{float64(-math.MinInt), math.Inf(1), math.Inf(-1), math.NaN(),
		math.Nextafter(float64(math.MinInt), math.Inf(-1)), strconv.FormatUint(uint64(math.MaxInt)+1, 10)} {
		if got, err := WeakInt(value, "size"); err == nil {
			t.Errorf("accepted %v as %d", value, got)
		}
	}
	for _, value := range []any{float64(math.MinInt), int64(math.MinInt), strconv.Itoa(math.MinInt)} {
		if got, err := WeakInt(value, "size"); err != nil || got != math.MinInt {
			t.Errorf("minimum integer %v returned %d, %v", value, got, err)
		}
	}
	if strconv.IntSize == 32 {
		if _, err := WeakInt(int64(math.MaxInt64), "size"); err == nil {
			t.Fatal("accepted a 64-bit integer on a 32-bit target")
		}
	}
}
