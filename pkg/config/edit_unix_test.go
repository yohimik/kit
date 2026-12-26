//go:build unix

package config

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

const fifoTimeout = 10 * time.Second

const editFIFOHelperEnv = "KIT_CONFIG_EDIT_FIFO_HELPER"

func TestPrepareEditsRefusesANamedPipe(t *testing.T) {
	if path := os.Getenv(editFIFOHelperEnv); path != "" {
		runEditFIFOHelper(t, path)
		return
	}
	path := filepath.Join(t.TempDir(), "app.json")
	if err := syscall.Mkfifo(path, privateFixtureMode); err != nil {
		t.Skipf("cannot create FIFO: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), fifoTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPrepareEditsRefusesANamedPipe$", "-test.count=1")
	cmd.Env = append(os.Environ(), editFIFOHelperEnv+"="+path)
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("preparing an edit blocked opening a FIFO\n%s", out)
	}
	if err != nil {
		t.Fatalf("FIFO helper failed: %v\n%s", err, out)
	}
}

// runEditFIFOHelper is the child's half: it reports a wrong answer by exit
// status, and a hang by never exiting.
func runEditFIFOHelper(t *testing.T, path string) {
	_, err := PrepareEdits(t.Context(), PrepareOptions{OverrideSettings: PrepareSettings{Path: path, Edits: []Edit{{KeyPath: []string{"tags"}, Value: []string{"new"}}}}})
	if err == nil || !strings.Contains(err.Error(), "refusing to rewrite a non-regular file") {
		fmt.Fprintf(os.Stderr, "PrepareEdits FIFO = %v\n", err)
		os.Exit(1)
	}
}

func TestPreparedEditRefusesTargetReplacedByANamedPipe(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"tags":["old"]}`})
	p, err := PrepareEdits(t.Context(), PrepareOptions{OverrideSettings: PrepareSettings{Path: path, Edits: []Edit{{KeyPath: []string{"tags"}, Value: []string{"new"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, privateFixtureMode); err != nil {
		t.Skipf("cannot create FIFO: %v", err)
	}
	if err := p.Commit(); err == nil || !strings.Contains(err.Error(), "refusing to rewrite a non-regular file") {
		t.Fatalf("commit = %v, want a non-regular refusal", err)
	}
	if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		t.Fatalf("replacement = %v, %v; want the FIFO kept", info, err)
	}
	if _, err := os.Lstat(path + BackupSuffix); !os.IsNotExist(err) {
		t.Errorf("backup was written before refusal: %v", err)
	}
}

func TestEndToEndAFileNobodyCanRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads what it likes")
	}
	dir := t.TempDir()
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: `{"areas": {}}`})
	if err := os.Chmod(path, inaccessibleMode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(path, fixtureFileMode); err != nil {
			t.Error(err)
		}
	})

	_, err := readTree(t, path)
	if !errors.Is(err, os.ErrPermission) {
		t.Fatalf("err = %v, want a permission failure", err)
	}
}

func TestEndToEndABackupThatCannotBeWritten(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes where it likes")
	}
	dir := t.TempDir()
	src := `{"tags": ["old"]}`
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: src})

	p, err := PrepareEdits(t.Context(), PrepareOptions{OverrideSettings: PrepareSettings{Path: path, Edits: []Edit{{KeyPath: []string{"tags"}, Value: []string{"new"}}}}})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if err := os.Chmod(dir, readOnlyDirectoryMode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(dir, fixtureDirectoryMode); err != nil {
			t.Error(err)
		}
	})

	err = p.Commit()
	if err == nil || !strings.Contains(err.Error(), "saving backup") {
		t.Fatalf("err = %v", err)
	}
	if got := readBack(t, path); got != src {
		t.Errorf("the config changed:\n%s", got)
	}
}
