package config

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yohimik/kit/pkg/clock"
)

func newTestCgroupParent(t testing.TB) string {
	t.Helper()
	root := os.Getenv("KIT_TEST_CGROUP_PARENT")
	if root == "" {
		t.Skip("set KIT_TEST_CGROUP_PARENT to a writable delegated cgroup v2 directory")
	}
	path, err := createShellCgroup(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Remove(path); err != nil {
			t.Errorf("test cgroup was not empty: %v", err)
		}
	})
	return path
}

func TestEndToEndCgroupShellRefusesInvalidParents(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		parent string
		want   error
	}{
		{"", os.ErrInvalid},
		{"relative", os.ErrInvalid},
		{filepath.Join(dir, "missing"), os.ErrNotExist},
		{dir, errors.ErrUnsupported},
	} {
		shell := CgroupShell{OverrideSettings: CgroupShellSettings{Parent: tc.parent}}
		if ok, err := shell.Evaluate(t.Context(), "echo ran > marker", dir); ok || !errors.Is(err, tc.want) {
			t.Fatalf("parent %q returned %t, %v", tc.parent, ok, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if ok, err := (CgroupShell{}).Evaluate(ctx, "echo ran > marker", dir); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled evaluation returned %t, %v", ok, err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatalf("unexpected files after refusing isolation: %v, %v", files, err)
	}
}

func TestEndToEndCgroupShell(t *testing.T) {
	parent := newTestCgroupParent(t)
	for _, tc := range []struct {
		name, finish string
		match        bool
		want         error
	}{
		{"success", "exit 0", true, nil},
		{"miss", "exit 1", false, nil},
		{"failure", "exit 2", false, nil},
		{"timeout", "wait", false, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			shell := CgroupShell{
				OverrideSettings: CgroupShellSettings{Parent: parent},
				Dependencies:     CgroupShellDependencies{Shell: Shell{OverrideSettings: ShellSettings{Env: []string{"STAGE=live", "PATH=" + os.Getenv("PATH")}}}},
			}
			if tc.want != nil {
				shell.Dependencies.Shell.OverrideSettings.Timeout = 500 * time.Millisecond
			}
			// A detached session must stay inside the evaluation's cgroup.
			const start = `[ "$STAGE" = live ] || exit 3
setsid sh -c 'cat /proc/self/cgroup > ready; exec sleep 5' &
while [ ! -s ready ]; do :; done
`
			ok, err := shell.Evaluate(t.Context(), start+tc.finish, dir)
			if tc.name == "failure" {
				var exit *exec.ExitError
				if !errors.As(err, &exit) || exit.ExitCode() != 2 {
					t.Fatalf("failure returned %v", err)
				}
			} else if !errors.Is(err, tc.want) {
				t.Fatalf("evaluation returned %v, want %v", err, tc.want)
			}
			if ok != tc.match {
				t.Fatalf("match %t, want %t", ok, tc.match)
			}
			raw, err := os.ReadFile(filepath.Join(dir, "ready"))
			if err != nil {
				t.Fatal(err)
			}
			// The unified hierarchy has an entry of the form 0::/path.
			_, group, found := strings.Cut(string(raw), "0::")
			group, _, _ = strings.Cut(group, "\n")
			if !found || filepath.Base(filepath.Dir(group)) != filepath.Base(parent) || !strings.HasPrefix(filepath.Base(group), cgroupPrefix) {
				t.Fatalf("wrong cgroup for detached child: %q", raw)
			}
			// The kernel will not remove a cgroup that still has live tasks.
			if _, err := os.Stat(filepath.Join(parent, filepath.Base(group))); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("cgroup still exists after evaluation: %v", err)
			}
		})
	}
}

func TestEndToEndCgroupShellReference(t *testing.T) {
	parent := newTestCgroupParent(t)
	dir := t.TempDir()
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"$ref":{"if":"false","then":"missing.json","elif":[{"if":"test -f live.json","then":"live.json"}]}}`})
	writeFile(t, fileFixture{dir: dir, name: "live.json", body: `{"stage":"live"}`})
	shell := CgroupShell{OverrideSettings: CgroupShellSettings{Parent: parent}}
	tree, err := NewLoader(Options{Dependencies: Dependencies{Condition: shell}}).ReadTree(t.Context(), path)
	if err != nil || tree.Root["stage"] != "live" {
		t.Fatalf("read returned %v, %v", tree, err)
	}
	shell.Dependencies.Shell.OverrideSettings.Path = filepath.Join(dir, "missing-shell")
	if ok, err := shell.Evaluate(t.Context(), "true", dir); ok || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing shell returned %t, %v", ok, err)
	}
}

func BenchmarkCgroupShellCondition(b *testing.B) {
	shell := CgroupShell{
		OverrideSettings: CgroupShellSettings{Parent: newTestCgroupParent(b)},
		Dependencies:     CgroupShellDependencies{Shell: Shell{OverrideSettings: ShellSettings{Env: []string{"STAGE=production"}}}},
	}
	dir := b.TempDir()
	ctx := b.Context()
	b.ReportAllocs()
	for b.Loop() {
		if ok, err := shell.Evaluate(ctx, `[ "$STAGE" = production ]`, dir); err != nil || !ok {
			b.Fatalf("condition returned %t, %v", ok, err)
		}
	}
}

// Exercise the real kernel's rejection path without requiring delegation.
// Neither a missing kill file nor a directory that merely looks like a
// cgroup may cause a retry outside isolation.
func TestEndToEndCgroupLaunchFailure(t *testing.T) {
	requireShell(t)
	dir := t.TempDir()
	run := func(path string) error {
		ctx, cmd, cancel := (Shell{}).prepare(t.Context(), "echo ran > marker", dir)
		defer cancel()
		ok, err := (CgroupShell{}).run(ctx, cmd, path)
		if ok || err == nil {
			t.Fatalf("invalid group returned %t, %v", ok, err)
		}
		return err
	}
	missing := filepath.Join(dir, "missing")
	if err := run(missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	group := t.TempDir()
	if err := run(group); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if _, err := os.Stat(group); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed to remove %q: %v", group, err)
	}
	group = t.TempDir()
	if err := os.WriteFile(filepath.Join(group, "cgroup.kill"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	err := run(group)
	if !errors.Is(err, syscall.ENOTEMPTY) || !strings.Contains(err.Error(), "start condition in cgroup") {
		t.Fatalf("expected launch and cleanup errors, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "marker")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("script ran without isolation: %v", err)
	}
}

func TestEndToEndCgroupShellCancellation(t *testing.T) {
	shell := CgroupShell{OverrideSettings: CgroupShellSettings{Parent: newTestCgroupParent(t)}}
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := shell.Evaluate(ctx, `setsid sh -c 'echo ready > running; exec sleep 5' & wait`, dir)
		done <- err
	}()
	for {
		if _, err := os.Stat(filepath.Join(dir, "running")); err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("first condition ended before cancellation: %v", err)
		case <-time.After(5 * time.Millisecond):
		}
	}
	// A second evaluation must only kill its own children.
	if ok, err := shell.Evaluate(t.Context(), "true", dir); !ok || err != nil {
		t.Fatalf("second condition returned %t, %v", ok, err)
	}
	select {
	case err := <-done:
		t.Fatalf("first condition interrupted by sibling: %v", err)
	default:
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled condition returned %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancellation did not stop the condition")
	}
}

func TestEndToEndCgroupNestedCleanup(t *testing.T) {
	parent := newTestCgroupParent(t)
	sibling, err := os.MkdirTemp(parent, "sibling-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Remove(sibling); err != nil {
			t.Errorf("sibling cgroup was affected: %v", err)
		}
	})

	dir := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	shell := CgroupShell{OverrideSettings: CgroupShellSettings{Parent: parent}}
	done := make(chan error, 1)
	go func() {
		_, err := shell.Evaluate(ctx, `setsid sh -c 'echo $$ > ready; exec sleep 5' & wait`, dir)
		done <- err
		close(done)
	}()
	defer func() { cancel(); <-done }()
	var pid []byte
	for len(pid) == 0 {
		select {
		case err := <-done:
			t.Fatalf("condition exited before child was ready: %v", err)
		case <-time.After(5 * time.Millisecond):
			pid, err = os.ReadFile(filepath.Join(dir, "ready"))
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
		}
	}
	// Reproduce a helper that delegates work to its own nested cgroup.
	groups, err := filepath.Glob(filepath.Join(parent, cgroupPrefix+"*"))
	if err != nil || len(groups) != 1 {
		t.Fatalf("evaluation groups %v, %v", groups, err)
	}
	leaf := filepath.Join(groups[0], "helper", "worker")
	if err := os.MkdirAll(leaf, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(leaf, "cgroup.procs"), pid, 0600); err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := <-done; err != context.Canceled {
		t.Fatalf("expected clean cancellation, got %v", err)
	}
	if _, err := os.Stat(groups[0]); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("nested group survived: %v", err)
	}
}

// Exercise cleanup boundaries on a regular filesystem too. Only child
// directories are ours to remove, never a file, link or sibling.
func TestEndToEndCgroupCleanupBoundaries(t *testing.T) {
	root := t.TempDir()
	group := filepath.Join(root, "group")
	leaf := filepath.Join(group, "helper", "leaf")
	if err := os.MkdirAll(leaf, 0755); err != nil {
		t.Fatal(err)
	}
	source := clock.NewMock(clock.MockOptions{})
	expired := cgroupCleanup{source: source, deadline: source.Now()}
	if err := expired.remove(t.Context(), group); !errors.Is(err, syscall.EBUSY) {
		t.Fatalf("expired cleanup: %v", err)
	}
	if _, err := os.Stat(leaf); err != nil {
		t.Fatalf("past deadline: %v", err)
	}
	sibling := filepath.Join(root, "sibling")
	if err := os.Mkdir(sibling, 0755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(group, "link")
	if err := os.Symlink(sibling, link); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(leaf, "control")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	// This child sorts after the blocked helper and can still be removed.
	removable := filepath.Join(group, "second")
	if err := os.Mkdir(removable, 0755); err != nil {
		t.Fatal(err)
	}
	shell := CgroupShell{Dependencies: CgroupShellDependencies{Clock: source}}
	var cause *os.PathError
	if err := shell.removeGroup(group); !errors.As(err, &cause) || cause.Path != leaf || !errors.Is(err, syscall.ENOTEMPTY) {
		t.Fatalf("expected leaf failure, got %v", err)
	}
	if _, err := os.Stat(removable); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("removable cgroup survived another child's failure: %v", err)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := shell.removeGroup(group); !errors.Is(err, syscall.ENOTEMPTY) {
		t.Fatalf("expected link left in place, got %v", err)
	}
	if _, err := os.Stat(leaf); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("leaf left behind: %v", err)
	}
	if _, err := os.Stat(link); err != nil {
		t.Fatalf("link or sibling removed: %v", err)
	}
}

func BenchmarkCgroupBackgroundJob(b *testing.B) {
	shell := CgroupShell{
		OverrideSettings: CgroupShellSettings{Parent: newTestCgroupParent(b)},
		Dependencies:     CgroupShellDependencies{Shell: Shell{OverrideSettings: ShellSettings{Env: []string{"STAGE=production"}}}},
	}
	dir := b.TempDir()
	ctx := b.Context()
	b.ReportAllocs()
	for b.Loop() {
		if ok, err := shell.Evaluate(ctx, `sleep 1 & [ "$STAGE" = production ]`, dir); !ok || err != nil {
			b.Fatalf("condition returned %t, %v", ok, err)
		}
	}
}

func TestEndToEndCgroupParentThroughLink(t *testing.T) {
	parent := newTestCgroupParent(t)
	child, err := os.MkdirTemp(parent, "service-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Remove(child); err != nil {
			t.Error(err)
		}
	})
	dir := t.TempDir()
	link := filepath.Join(dir, "service")
	if err := os.Symlink(child, link); err != nil {
		t.Fatal(err)
	}
	// Resolve the parent of the link target, as the kernel does for mkdir.
	shell := CgroupShell{OverrideSettings: CgroupShellSettings{Parent: link + "/.."}}
	if ok, err := shell.Evaluate(t.Context(), "true", dir); !ok || err != nil {
		t.Fatalf("delegated parent via link returned %t, %v", ok, err)
	}
}

func TestEndToEndCgroupCleanupThroughLink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "delegated", "service")
	nested := filepath.Join(dir, "delegated", "condition", "worker")
	unrelated := filepath.Join(dir, "condition", "worker")
	for _, path := range []string{target, nested, unrelated} {
		if err := os.MkdirAll(path, 0755); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(dir, "service")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	err := (CgroupShell{}).removeGroup(link + "/../condition")
	if err != nil {
		t.Errorf("cleanup via link failed: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(nested)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("condition directory survived: %v", err)
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Errorf("unrelated directory affected: %v", err)
	}
}

type advancingClock struct {
	*clock.Mock
}

func (source advancingClock) Now() time.Time {
	return source.Advance(cgroupRemovalTimeout / 2)
}

func TestEndToEndCgroupCleanupClock(t *testing.T) {
	group := t.TempDir()
	leaf := filepath.Join(group, "child", "leaf")
	if err := os.MkdirAll(leaf, 0755); err != nil {
		t.Fatal(err)
	}
	source := advancingClock{clock.NewMock(clock.MockOptions{})}
	loader := NewLoader(Options{Dependencies: Dependencies{Condition: CgroupShell{}, Clock: source}})
	shell := loader.Options().Dependencies.Condition.(CgroupShell)
	err := shell.removeGroup(group)
	var cause *os.PathError
	if !errors.As(err, &cause) || !errors.Is(err, syscall.EBUSY) || cause.Path != filepath.Dir(leaf) {
		t.Fatalf("nested cleanup missed the shared deadline: %v", err)
	}
	if _, err := os.Stat(leaf); err != nil {
		t.Fatalf("removed the leaf after expiry: %v", err)
	}
}

func TestEndToEndFrozenCgroupCleanupClock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		source := clock.NewMock(clock.MockOptions{})
		cleanup := cgroupCleanup{source: source, deadline: source.Now().Add(cgroupRemovalTimeout)}
		ctx, cancel := context.WithTimeout(t.Context(), cgroupRemovalTimeout)
		defer cancel()
		if cleanup.isExpired(ctx) {
			t.Fatal("fresh cleanup deadline expired")
		}
		source.Advance(-time.Hour)
		time.Sleep(cgroupRemovalTimeout)
		synctest.Wait()
		if !cleanup.isExpired(ctx) {
			t.Fatal("a stopped or rewound clock allowed unbounded retries")
		}
	})
}
