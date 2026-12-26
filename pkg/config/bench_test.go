package config

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	nestedKeyInterval    = 10
	nestedBranchKeyCount = 10
	benchmarkAreaCount   = 20
	benchmarkEnvKeyCount = 32
	envPairsPerKey       = 2
	mixedCaseInterval    = 3
	benchmarkJSONPath    = "/bench/app.json"
	smallKeyCount        = 10
	mediumKeyCount       = 100
	largeKeyCount        = 1000
)

// Derive values from key indexes to keep workloads reproducible.
func renderBenchmarkDocument(format string, n int) string {
	var b strings.Builder
	switch format {
	case "json":
		b.WriteString("{\n")
		for i := firstIndex; i < n; i++ {
			if i > 0 {
				b.WriteString(",\n")
			}
			key := formatBenchmarkKey(i)
			if i%nestedKeyInterval == 0 {
				fmt.Fprintf(&b, "  %q: {\"name\": %q, \"count\": %d, \"tags\": [%q, %q]}",
					key, key, i, "a"+strconv.Itoa(i), "b"+strconv.Itoa(i))
				continue
			}
			fmt.Fprintf(&b, "  %q: %q", key, "value"+strconv.Itoa(i))
		}
		b.WriteString("\n}\n")
	case "yaml":
		for i := firstIndex; i < n; i++ {
			key := formatBenchmarkKey(i)
			if i%nestedKeyInterval == 0 {
				fmt.Fprintf(&b, "%s:\n  name: %s\n  count: %d\n  tags: [a%d, b%d]\n", key, key, i, i, i)
				continue
			}
			fmt.Fprintf(&b, "%s: value%d\n", key, i)
		}
	case "toml":
		for i := firstIndex; i < n; i++ {
			if i%nestedKeyInterval != 0 {
				fmt.Fprintf(&b, "%s = \"value%d\"\n", formatBenchmarkKey(i), i)
			}
		}
		for i := firstIndex; i < n; i += nestedKeyInterval {
			key := formatBenchmarkKey(i)
			fmt.Fprintf(&b, "\n[%s]\nname = %q\ncount = %d\ntags = [\"a%d\", \"b%d\"]\n", key, key, i, i, i)
		}
	}
	return b.String()
}

// Mixed case exercises both paths through Fold.
func formatBenchmarkKey(i int) string {
	if i%mixedCaseInterval == 0 {
		return fmt.Sprintf("Key%03d", i)
	}
	return fmt.Sprintf("key%03d", i)
}

// newBenchmarkLoader serves a set of documents from memory.
func newBenchmarkLoader(files map[string]string) *Loader {
	return NewLoader(Options{
		Dependencies: Dependencies{
			ReadFile: func(path string) ([]byte, error) {
				body, ok := files[filepath.ToSlash(path)]
				if !ok {
					return nil, os.ErrNotExist
				}
				return []byte(body), nil
			},
		},
	})
}

func BenchmarkReadTree(b *testing.B) {
	for _, format := range []string{"json", "yaml", "toml"} {
		for _, size := range []struct {
			name string
			n    int
		}{{name: "small", n: smallKeyCount}, {name: "medium", n: mediumKeyCount}, {name: "large", n: largeKeyCount}} {
			doc := renderBenchmarkDocument(format, size.n)
			path := "/bench/app." + format
			l := newBenchmarkLoader(map[string]string{path: doc})
			ctx := b.Context()
			b.Run(format+"/"+size.name, func(b *testing.B) {
				b.ReportAllocs()
				b.SetBytes(int64(len(doc)))
				for b.Loop() {
					if _, err := l.ReadTree(ctx, path); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

// buildBenchmarkChain is a chain of n files, each referencing the next, with the last
// one holding a small document.
func buildBenchmarkChain(n int) (map[string]string, string) {
	files := map[string]string{}
	for i := firstIndex; i < n; i++ {
		files[fmt.Sprintf("/bench/f%d.json", i)] =
			fmt.Sprintf(`{"next": {"$ref": "./f%d.json"}}`, i+1)
	}
	files[fmt.Sprintf("/bench/f%d.json", n)] = renderBenchmarkDocument("json", smallKeyCount)
	return files, "/bench/f0.json"
}

func BenchmarkRefDepth(b *testing.B) {
	for _, depth := range []int{1, 8, 32} {
		files, path := buildBenchmarkChain(depth)
		l := newBenchmarkLoader(files)
		ctx := b.Context()
		b.Run(strconv.Itoa(depth), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := l.ReadTree(ctx, path); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkRefWidth(b *testing.B) {
	for _, width := range []int{2, 8, 32} {
		files := map[string]string{}
		targets := make([]string, 0, width)
		for i := firstIndex; i < width; i++ {
			name := fmt.Sprintf("./part%d.json", i)
			targets = append(targets, strconv.Quote(name))
			files[fmt.Sprintf("/bench/part%d.json", i)] =
				fmt.Sprintf(`{"key%03d": "value", "shared": %d}`, i, i)
		}
		files[benchmarkJSONPath] = `{"merged": {"$ref": [` + strings.Join(targets, ", ") + `]}}`
		l := newBenchmarkLoader(files)
		ctx := b.Context()
		b.Run(strconv.Itoa(width), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := l.ReadTree(ctx, benchmarkJSONPath); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// buildBenchmarkTrees are the four shapes Settings has a rule about.
func buildBenchmarkTrees() map[string]map[string]any {
	flat := make(map[string]any, mediumKeyCount)
	dotted := make(map[string]any, mediumKeyCount)
	hollow := make(map[string]any, mediumKeyCount)
	nested := make(map[string]any, mediumKeyCount/nestedBranchKeyCount)
	for i := firstIndex; i < mediumKeyCount; i++ {
		key := formatBenchmarkKey(i)
		flat[key] = "value" + strconv.Itoa(i)
		dotted[key+".inner.leaf"] = "value" + strconv.Itoa(i)
		hollow[key] = map[string]any{"inner": map[string]any{}}
	}
	for i := firstIndex; i < mediumKeyCount/nestedBranchKeyCount; i++ {
		level := map[string]any{}
		for j := firstIndex; j < nestedBranchKeyCount; j++ {
			level[formatBenchmarkKey(j)] = "value" + strconv.Itoa(j)
		}
		nested[formatBenchmarkKey(i)] = level
	}
	return map[string]map[string]any{
		"flat": flat, "nested": nested, "dotted": dotted, "empty-objects": hollow,
	}
}

func BenchmarkSettings(b *testing.B) {
	l := NewLoader(Options{})
	for name, root := range buildBenchmarkTrees() {
		tree := &Tree{Root: root}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = tree.Settings(l, nil)
			}
		})
	}
}

func BenchmarkOverrides(b *testing.B) {
	l := NewLoader(Options{})
	tree := &Tree{Root: buildBenchmarkTrees()["nested"]}
	ov := Overrides{
		"Key000.Key003":             "override",
		"key001.key004":             "override",
		"missing.deep":              "created",
		formatBenchmarkKey(9) + ".": "odd",
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = tree.Settings(l, ov)
	}
}

// buildDecodeFixtures is the settings map the decode benchmarks read: a small one,
// a full one naming every key of the model, and one whose keys are all spelled
// in a case the table is not keyed by.
func buildDecodeFixtures() map[string]map[string]any {
	full := map[string]any{
		"name":        "app",
		"shell":       []any{"/bin/sh", "-c"},
		"concurrency": []any{4, 2},
		"loglevel":    "warn",
		"strict":      true,
		"quiet":       false,
		"verbose":     true,
		"env":         map[string]any{"PATH": "/usr/bin", "HOME": "/root", "LANG": "C"},
		"custom":      map[string]any{"team": "platform", "oncall": "nobody"},
		"flow":        map[string]any{"build": []any{"compile"}, "publish": []any{"ship"}},
		"tags":        []any{"a", "b", "c"},
		"hooks": []any{
			map[string]any{"url": "one", "events": []any{"a"}, "retries": 3},
			map[string]any{"url": "two", "events": []any{"b"}, "enabled": true},
		},
		"areas": map[string]any{},
	}
	areas := map[string]any{}
	for i := firstIndex; i < benchmarkAreaCount; i++ {
		areas[formatBenchmarkKey(i)] = map[string]any{
			"path":       []any{"pkgs/" + formatBenchmarkKey(i)},
			"versioning": "fixed",
			"env":        map[string]any{"A": "1"},
		}
	}
	full["areas"] = areas

	folded := make(map[string]any, len(full))
	for key, v := range full {
		folded[strings.ToUpper(key[:1])+key[1:]] = v
	}
	return map[string]map[string]any{
		"small":    {"name": "app", "loglevel": "warn", "tags": []any{"a"}},
		"full":     full,
		"fold-hit": folded,
	}
}

func BenchmarkDecode(b *testing.B) {
	for name, src := range buildDecodeFixtures() {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				var cfg appConfig
				if err := DecodeObject(src, "", appFields(&cfg)); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkLoad is the whole pipeline: read a split configuration, render the
// settings with an override over it, decode into the model.
func BenchmarkLoad(b *testing.B) {
	files := map[string]string{
		benchmarkJSONPath: `{
			"name": "app",
			"loglevel": "info",
			"env": {"$ref": "./env.yaml"},
			"areas": {"$ref": ["./base.json", "./extra.json"]},
			"hooks": [{"url": "one", "events": "a,b"}]
		}`,
		"/bench/env.yaml":   "PATH: /usr/bin\nHOME: /root\n",
		"/bench/base.json":  `{"libs": {"path": "pkgs", "versioning": "fixed"}}`,
		"/bench/extra.json": `{"apps": {"path": ["apps", "extra"]}}`,
	}
	l := newBenchmarkLoader(files)
	ctx := b.Context()
	ov := Overrides{"logLevel": "warn"}

	b.ReportAllocs()
	for b.Loop() {
		tree, err := l.ReadTree(ctx, benchmarkJSONPath)
		if err != nil {
			b.Fatal(err)
		}
		var cfg appConfig
		if err := DecodeObject(tree.Settings(l, ov), "", appFields(&cfg)); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkResolve is the ascent, which stats real directories and so runs
// against a real temp tree.
func BenchmarkResolve(b *testing.B) {
	for _, depth := range []int{1, 4, 16} {
		dir := b.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "app.json"),
			[]byte(`{"areas": {"libs": {"path": "pkgs"}}}`), fixtureFileMode); err != nil {
			b.Fatal(err)
		}
		deep := dir
		for i := firstIndex; i < depth; i++ {
			deep = filepath.Join(deep, "d"+strconv.Itoa(i))
		}
		if err := os.MkdirAll(deep, fixtureDirectoryMode); err != nil {
			b.Fatal(err)
		}
		l := NewLoader(Options{})
		r := Resolver{
			Names:    []string{"app.json", "app.yaml"},
			Classify: MarkerClassify([]string{"areas"}, []string{"hooks"}),
			Owns:     FolderOwner("areas", "path"),
		}
		ctx := b.Context()
		b.Run(strconv.Itoa(depth), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, _, err := l.Resolve(ctx, deep, r); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkEnvBinding(b *testing.B) {
	keys := make([]string, initialLength, benchmarkEnvKeyCount)
	environ := make([]string, initialLength, benchmarkEnvKeyCount*envPairsPerKey)
	for i := firstIndex; i < benchmarkEnvKeyCount; i++ {
		key := "section" + strconv.Itoa(i) + ".value"
		keys = append(keys, key)
		environ = append(environ, EnvVarName("APP_", key, ".")+"=v")
		environ = append(environ, "UNRELATED"+strconv.Itoa(i)+"=v")
	}
	binding := EnvBinding{
		OverrideSettings: EnvBindingSettings{Prefix: "APP_", Keys: keys},
		Dependencies:     EnvBindingDependencies{Environ: environ},
	}
	ctx := b.Context()

	b.ReportAllocs()
	for b.Loop() {
		if _, err := binding.Overrides(ctx); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkApplyEdits(b *testing.B) {
	for _, format := range []string{"json", "yaml"} {
		doc := renderBenchmarkDocument(format, mediumKeyCount)
		ctx := b.Context()
		b.Run(format, func(b *testing.B) {
			dir := b.TempDir()
			path := filepath.Join(dir, "app."+format)
			b.ReportAllocs()
			for b.Loop() {
				b.StopTimer()
				if err := os.WriteFile(path, []byte(doc), fixtureFileMode); err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
				err := ApplyEdits(ctx, path, []Edit{
					{KeyPath: []string{formatBenchmarkKey(1)}, Value: []string{"one", "two"}},
				})
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkFold(b *testing.B) {
	for _, tc := range []struct{ name, in string }{
		{name: "lower", in: "loglevel"},
		{name: "mixed", in: "LogLevel"},
		{name: "unicode", in: "logLevelÄ"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = Fold(tc.in)
			}
		})
	}
}

func BenchmarkReadSettings(b *testing.B) {
	loader := NewLoader(Options{
		Dependencies: Dependencies{
			ReadFile: func(path string) ([]byte, error) {
				if path == "app.json" {
					return []byte(`{"$ref":{"if":"true","then":"live.json"}}`), nil
				}
				return []byte(`{"name":"service","server":{"port":80,"host":"local"}}`), nil
			},
			Condition: ConditionFunc(func(context.Context, string, string) (bool, error) { return true, nil }),
		},
	})
	sources := Sources{
		Environment: EnvBinding{
			OverrideSettings: EnvBindingSettings{Prefix: "APP_", Keys: []string{"server.port"}},
			Dependencies:     EnvBindingDependencies{Environ: []string{"APP_SERVER_PORT=81"}},
		},
		Flags: Overrides{"server.port": 8080},
	}
	ctx := b.Context()
	b.ReportAllocs()
	for b.Loop() {
		if _, _, err := loader.ReadSettings(ctx, "app.json", sources); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkUnmatchedEnvironment(b *testing.B) {
	env := make([]string, benchmarkEnvKeyCount)
	for i := range env {
		env[i] = "APP_UNUSED_" + strconv.Itoa(i) + "=value"
	}
	binding := EnvBinding{
		OverrideSettings: EnvBindingSettings{Prefix: "APP_", Keys: []string{"name"}},
		Dependencies:     EnvBindingDependencies{Environ: env},
	}
	ctx := b.Context()
	b.ReportAllocs()
	for b.Loop() {
		if overrides, err := binding.Overrides(ctx); overrides != nil || err != nil {
			b.Fatalf("unexpected overrides %v, %v", overrides, err)
		}
	}
}

// Keep file I/O out of the measurement. The wide fixtures include an
// unrelated list that must not be decoded a second time to check ownership.
func newEditBenchmarkLoader(path, body string) *Loader {
	files := map[string][]byte{
		path: []byte(body),
		filepath.Join(filepath.Dir(path), "db.json"): []byte(`{"port":80}`),
	}
	return NewLoader(Options{
		Dependencies: Dependencies{
			ReadFile: func(name string) ([]byte, error) {
				content, ok := files[name]
				if !ok {
					return nil, os.ErrNotExist
				}
				return content, nil
			},
		},
	})
}

func BenchmarkResolveEdit(b *testing.B) {
	for _, tc := range []struct{ name, path, body string }{
		{"JSON", "app.json", `{"db":{"$ref":"db.json"},"local":"here"}`},
		{"YAML", "app.yaml", "db: {$ref: db.json}\nlocal: here\n"},
		{"JSONWide", "app.json", `{"db":{"$ref":"db.json"},"data":[` + strings.Repeat("123,", 2000) + "0]}"},
		{"YAMLWide", "app.yaml", "db: {$ref: db.json}\ndata: [" + strings.Repeat("123,", 2000) + "0]\n"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			path := filepath.Join(b.TempDir(), tc.path)
			want := filepath.Join(filepath.Dir(path), "db.json")
			l := newEditBenchmarkLoader(path, tc.body)
			ctx := b.Context()
			keys := []string{"db", "port"}
			b.ReportAllocs()
			for b.Loop() {
				owner, rest, err := l.ResolveEdit(ctx, path, keys)
				if err != nil || owner != want || !slices.Equal(rest, keys[1:]) {
					b.Fatalf("owner %q %q, %v", owner, rest, err)
				}
			}
		})
	}
}

func BenchmarkShellCondition(b *testing.B) {
	requireShell(b)
	shell := Shell{OverrideSettings: ShellSettings{Env: []string{"STAGE=production"}}}
	dir := b.TempDir()
	ctx := b.Context()
	b.ReportAllocs()
	for b.Loop() {
		if ok, err := shell.Evaluate(ctx, `[ "$STAGE" = production ]`, dir); err != nil || !ok {
			b.Fatalf("condition returned %t, %v", ok, err)
		}
	}
}

func newConditionBenchmarkLoader(path string, size int) *Loader {
	items := strings.TrimSuffix(strings.Repeat("123,", size), ",")
	content := []byte(`{"db":{"$ref":{"if":"true","then":"live.json"}},"items":[` + items + `]}`)
	live := []byte(`{"port":80}`)
	return NewLoader(Options{
		Dependencies: Dependencies{
			ReadFile: func(file string) ([]byte, error) {
				if file == path {
					return content, nil
				}
				return live, nil
			},
			Condition: ConditionFunc(func(context.Context, string, string) (bool, error) { return true, nil }),
		},
	})
}

// Separate condition selection from the cost of starting a shell.
func BenchmarkConditionalReference(b *testing.B) {
	for _, size := range []int{0, 4096} {
		path := filepath.Join(b.TempDir(), "root.json")
		l := newConditionBenchmarkLoader(path, size)
		b.Run(strconv.Itoa(size), func(b *testing.B) {
			ctx := b.Context()
			b.ReportAllocs()
			for b.Loop() {
				tree, err := l.ReadTree(ctx, path)
				if err != nil || len(tree.Files) != 2 {
					b.Fatalf("read returned %v, %v", tree, err)
				}
			}
		})
	}
}
