package config

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestEndToEndShellStopsBackgroundJobs(t *testing.T) {
	requireShell(t)
	dir := t.TempDir()
	// Even on a regression, each escaped job writes a marker and exits
	// on its own. Check all four exit paths in the same time window.
	const job = `(sleep 0.4; echo survived > "$1") & `
	for _, tc := range []struct {
		name, finish string
		match        bool
		wantError    bool
	}{
		{"success", "exit 0", true, false},
		{"miss", "exit 1", false, false},
		{"failure", "exit 2", false, true},
		{"timeout", "wait", false, true},
	} {
		shell := Shell{}
		if tc.name == "timeout" {
			shell.OverrideSettings.Timeout = 100 * time.Millisecond
		}
		ok, err := shell.Evaluate(t.Context(), "set -- "+tc.name+"; "+job+tc.finish, dir)
		if ok != tc.match || (err != nil) != tc.wantError {
			t.Fatalf("%s returned %t, %v", tc.name, ok, err)
		}
		if tc.name == "timeout" && !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("timeout returned %v", err)
		}
	}
	time.Sleep(500 * time.Millisecond)
	for _, name := range []string{"success", "miss", "failure", "timeout"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s left a running job: %v", name, err)
		}
	}
}
