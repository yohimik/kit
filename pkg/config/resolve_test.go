package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const unreadableExclusionErrorMessage = "the folder's exclude file is unreadable"

// appResolver is the test language's ascent: a root declares `areas`, a
// candidate declares `hooks` — which a folder's own file declares too — and a
// root owns the folder one of its areas names.
func appResolver() Resolver {
	return Resolver{
		Names:    []string{"app.json", "app.yaml", "app.toml"},
		Classify: MarkerClassify([]string{"areas"}, []string{"hooks"}),
		Owns:     FolderOwner("areas", "path"),
	}
}

func resolve(t *testing.T, dir string, r Resolver) (string, string, error) {
	t.Helper()
	return NewLoader(Options{}).Resolve(t.Context(), dir, r)
}

func TestResolveFindsTheFileInTheDirectoryItself(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "app.yaml", body: "areas:\n  libs:\n    path: pkgs\n"})
	want := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"areas": {"libs": {"path": "pkgs"}}}`})

	path, root, err := resolve(t, dir, appResolver())
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if path != want || root != dir {
		t.Errorf("resolve = %q, %q; want %q, %q", path, root, want, dir)
	}
}

func TestResolveAscendsToTheRoot(t *testing.T) {
	dir := t.TempDir()
	want := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"areas": {"libs": {"path": "pkgs"}}}`})
	deep := filepath.Join(dir, "pkgs", "core", "src")
	if err := os.MkdirAll(deep, fixtureDirectoryMode); err != nil {
		t.Fatal(err)
	}

	path, root, err := resolve(t, deep, appResolver())
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if path != want || root != dir {
		t.Errorf("resolve = %q, %q; want %q, %q", path, root, want, dir)
	}
}

func TestResolveStopsAtABrokenFile(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"areas": {"libs": {"path": "pkgs"}}}`})
	sub := filepath.Join(dir, "pkgs")
	broken := writeFile(t, fileFixture{dir: sub, name: "app.json", body: "{not json"})

	path, root, err := resolve(t, sub, appResolver())
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if path != broken || root != sub {
		t.Errorf("resolve = %q, %q; want the broken file %q", path, root, broken)
	}
}

func TestResolveRemembersACandidateUntilARootClaimsIt(t *testing.T) {
	t.Run("the root owns the folder", func(t *testing.T) {
		dir := t.TempDir()
		root := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"areas": {"libs": {"path": "pkgs"}}}`})
		sub := filepath.Join(dir, "pkgs")
		writeFile(t, fileFixture{dir: sub, name: "app.json", body: `{"hooks": [{"url": "u"}]}`})

		path, at, err := resolve(t, sub, appResolver())
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if path != root || at != dir {
			t.Errorf("resolve = %q, %q; want the owning root %q", path, at, root)
		}
	})

	t.Run("the root names some other folder", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"areas": {"libs": {"path": "elsewhere"}}}`})
		sub := filepath.Join(dir, "pkgs")
		own := writeFile(t, fileFixture{dir: sub, name: "app.json", body: `{"hooks": [{"url": "u"}]}`})

		path, at, err := resolve(t, sub, appResolver())
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if path != own || at != sub {
			t.Errorf("resolve = %q, %q; want the folder's own %q", path, at, own)
		}
	})

	t.Run("the root claims a symlinked folder", func(t *testing.T) {
		dir := t.TempDir()
		real := filepath.Join(dir, "real")
		if err := os.MkdirAll(real, fixtureDirectoryMode); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(real, filepath.Join(dir, "linked")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		root := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"areas": {"libs": {"path": ["other", "linked"]}}}`})
		writeFile(t, fileFixture{dir: real, name: "app.json", body: `{"hooks": [{"url": "u"}]}`})

		// Folders are compared by identity, so a space reached by one name owns
		// the file found under the other.
		path, _, err := resolve(t, real, appResolver())
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if path != root {
			t.Errorf("resolve = %q, want the owning root %q", path, root)
		}
	})
}

func TestResolveFallsBackToTheNearestFile(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "pkgs", "core")
	near := writeFile(t, fileFixture{dir: sub, name: "app.json", body: `{"name": "core"}`})
	writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"name": "root"}`})

	path, at, err := resolve(t, sub, appResolver())
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if path != near || at != sub {
		t.Errorf("resolve = %q, %q; want the nearest %q", path, at, near)
	}
}

func TestResolveCandidateOutranksAFallback(t *testing.T) {
	dir := t.TempDir()
	mid := filepath.Join(dir, "pkgs")
	deep := filepath.Join(mid, "core")
	writeFile(t, fileFixture{dir: deep, name: "app.json", body: `{"name": "core"}`})
	candidate := writeFile(t, fileFixture{dir: mid, name: "app.json", body: `{"hooks": [{"url": "u"}]}`})

	path, at, err := resolve(t, deep, appResolver())
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if path != candidate || at != mid {
		t.Errorf("resolve = %q, %q; want %q", path, at, candidate)
	}
}

func TestResolveFindsNothing(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "empty")
	if err := os.MkdirAll(sub, fixtureDirectoryMode); err != nil {
		t.Fatal(err)
	}

	_, _, err := resolve(t, sub, appResolver())
	if !errors.Is(err, ErrNoConfig) {
		t.Fatalf("err = %v, want ErrNoConfig", err)
	}
	var none *NoConfigError
	if !errors.As(err, &none) || none.Dir() != sub {
		t.Fatalf("err = %#v", none)
	}
	want := "no config file found in " + sub +
		" or any parent directory (tried app.json, app.yaml, app.toml)"
	if err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

func TestResolveCandidatesErrorsComeBackUnchanged(t *testing.T) {
	cause := errors.New(unreadableExclusionErrorMessage)
	r := appResolver()
	r.Candidates = func(string) ([]string, error) { return nil, cause }

	_, _, err := resolve(t, t.TempDir(), r)
	if !errors.Is(err, cause) {
		t.Fatalf("err = %v, want the caller's own", err)
	}
}

func TestResolveCandidatesMayExcludeAName(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"areas": {"libs": {"path": "pkgs"}}}`})
	want := writeFile(t, fileFixture{dir: dir, name: "app.yaml", body: "areas:\n  libs:\n    path: pkgs\n"})

	r := appResolver()
	r.Candidates = func(at string) ([]string, error) {
		var present []string
		for _, name := range r.Names {
			if name == "app.json" {
				continue
			}
			if _, err := os.Stat(filepath.Join(at, name)); err == nil {
				present = append(present, name)
			}
		}
		return present, nil
	}

	path, _, err := resolve(t, dir, r)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if path != want {
		t.Errorf("resolve = %q, want %q", path, want)
	}
}

func TestResolveWithoutAClassifierTakesTheFirstFile(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"name": "root"}`})
	sub := filepath.Join(dir, "pkgs")
	want := writeFile(t, fileFixture{dir: sub, name: "app.json", body: `{"name": "sub"}`})

	path, at, err := resolve(t, sub, Resolver{Names: []string{"app.json"}})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if path != want || at != sub {
		t.Errorf("resolve = %q, %q; want %q", path, at, want)
	}
}

func TestResolveWithoutAnOwnerKeepsTheCandidate(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"areas": {"libs": {"path": "pkgs"}}}`})
	sub := filepath.Join(dir, "pkgs")
	want := writeFile(t, fileFixture{dir: sub, name: "app.json", body: `{"hooks": [{"url": "u"}]}`})

	r := appResolver()
	r.Owns = nil
	path, _, err := resolve(t, sub, r)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if path != want {
		t.Errorf("resolve = %q, want the candidate %q", path, want)
	}
}

func TestMarkerClassify(t *testing.T) {
	classify := MarkerClassify([]string{"areas"}, []string{"hooks"})
	for _, tc := range []struct {
		name string
		root map[string]any
		want Class
	}{
		{"a root", map[string]any{"AREAS": map[string]any{"libs": nil}}, ClassRoot},
		{"a candidate", map[string]any{"Hooks": []any{}}, ClassCandidate},
		{"neither", map[string]any{"name": "n"}, ClassFallback},
		{"an empty declaration", map[string]any{"areas": nil, "hooks": nil}, ClassFallback},
		{"both", map[string]any{"areas": map[string]any{}, "hooks": []any{}}, ClassRoot},
	} {
		if got := classify(tc.root); got != tc.want {
			t.Errorf("%s: classify = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestFolderOwnerReadsTheRawShape(t *testing.T) {
	dir := t.TempDir()
	owned := filepath.Join(dir, "pkgs")
	other := filepath.Join(dir, "other")
	for _, d := range []string{owned, other} {
		if err := os.MkdirAll(d, fixtureDirectoryMode); err != nil {
			t.Fatal(err)
		}
	}
	owns := FolderOwner("areas", "path")

	for _, tc := range []struct {
		name string
		root map[string]any
		dir  string
		want bool
	}{
		{"a scalar path", map[string]any{"areas": map[string]any{"libs": map[string]any{"path": "pkgs"}}}, owned, true},
		{"a list of paths", map[string]any{"areas": map[string]any{
			"libs": map[string]any{"Path": []any{"", "pkgs"}}}}, owned, true},
		{"some other folder", map[string]any{"areas": map[string]any{
			"libs": map[string]any{"path": "pkgs"}}}, other, false},
		{"no collection", map[string]any{"name": "n"}, owned, false},
		{"the collection is not an object", map[string]any{"areas": "n"}, owned, false},
		{"an entry that is not an object", map[string]any{"areas": map[string]any{"libs": "n"}}, owned, false},
		{"an entry with no path", map[string]any{"areas": map[string]any{"libs": map[string]any{}}}, owned, false},
		{"a path of the wrong shape", map[string]any{"areas": map[string]any{
			"libs": map[string]any{"path": []any{7}}}}, owned, false},
		{"a path that is a number", map[string]any{"areas": map[string]any{
			"libs": map[string]any{"path": 7}}}, owned, false},
		{"a folder that is not there", map[string]any{"areas": map[string]any{
			"libs": map[string]any{"path": "pkgs"}}}, filepath.Join(dir, "absent"), false},
	} {
		if got := owns(tc.root, dir, tc.dir); got != tc.want {
			t.Errorf("%s: owns = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestAscentEndsAtTheFilesystemRoot(t *testing.T) {
	dirs := listAncestors(filepath.Join(t.TempDir(), "a", "b"))
	if len(dirs) < 3 {
		t.Fatalf("ascent = %#v", dirs)
	}
	last := dirs[len(dirs)-1]
	if last != filepath.Dir(last) {
		t.Errorf("the walk ended at %q, which is not the filesystem root", last)
	}
	if !strings.HasSuffix(dirs[0], filepath.Join("a", "b")) {
		t.Errorf("the walk started at %q", dirs[0])
	}
}

func TestResolveTreeHandsBackTheTreeItParsed(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files map[string]string
		start string
		want  string
	}{
		{"the root", map[string]string{"app.json": `{"areas": {"libs": {"path": "pkgs"}}}`}, "pkgs/core", "app.json"},
		{"a remembered candidate", map[string]string{
			"app.json":      `{"areas": {"libs": {"path": "elsewhere"}}}`,
			"pkgs/app.json": `{"hooks": [{"$ref": "./hook.json"}]}`, "pkgs/hook.json": `{"url": "u"}`,
		}, "pkgs", "pkgs/app.json"},
		{"the nearest fallback", map[string]string{
			"app.json": `{"name": "root"}`, "pkgs/core/app.json": `{"name": "core"}`,
		}, "pkgs/core", "pkgs/core/app.json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, body := range tc.files {
				writeFile(t, fileFixture{dir: filepath.Join(dir, filepath.Dir(name)), name: filepath.Base(name), body: body})
			}
			start := filepath.Join(dir, filepath.FromSlash(tc.start))
			if err := os.MkdirAll(start, fixtureDirectoryMode); err != nil {
				t.Fatal(err)
			}
			reads := map[string]int{}
			l := NewLoader(Options{
				Dependencies: Dependencies{
					ReadFile: func(path string) ([]byte, error) {
						reads[path]++
						return os.ReadFile(path)
					},
				},
			})
			found, err := l.ResolveTree(t.Context(), start, appResolver())
			if err != nil {
				t.Fatalf("resolve: %v", err)
			}
			want := filepath.Join(dir, filepath.FromSlash(tc.want))
			if found.Path != want || found.Root != filepath.Dir(want) {
				t.Fatalf("resolve = %q, %q; want %q", found.Path, found.Root, want)
			}
			for path, n := range reads {
				if n != 1 {
					t.Errorf("%s read %d times", path, n)
				}
			}
			parsed, err := NewLoader(Options{}).ReadTree(t.Context(), want)
			if err != nil {
				t.Fatal(err)
			}
			if found.Tree == nil || !reflect.DeepEqual(found.Tree, parsed) {
				t.Errorf("tree = %#v; want %#v", found.Tree, parsed)
			}
		})
	}

	t.Run("a file that cannot be read", func(t *testing.T) {
		dir := t.TempDir()
		broken := writeFile(t, fileFixture{dir: dir, name: "app.json", body: "{not json"})
		found, err := NewLoader(Options{}).ResolveTree(t.Context(), dir, appResolver())
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if found.Path != broken || found.Tree != nil {
			t.Errorf("resolve = %q with tree %v; want %q and no tree", found.Path, found.Tree, broken)
		}
	})
}

func TestEndToEndResolveBrokenLocalLink(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"areas":{}}`})
	local := filepath.Join(dir, "local")
	writeFile(t, fileFixture{dir: local, name: "app.yaml", body: "areas: {}"})
	link := filepath.Join(local, "app.json")
	if err := os.Symlink("missing.json", link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	result, err := NewLoader(Options{}).ResolveTree(t.Context(), local, appResolver())
	if err != nil || result.Path != link || result.Tree != nil {
		t.Fatalf("broken preferred file was skipped: %+v, %v", result, err)
	}
}
