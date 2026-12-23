package config

import (
	"errors"
	"os"
	"strings"
	"syscall"
	"testing"
)

// Windows chmod toggles the read-only attribute. Use an exclusive handle
// to block reads and replacement without modifying the user's ACLs.
func lockFile(t *testing.T, path string) {
	t.Helper()
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := syscall.CreateFile(name, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := syscall.CloseHandle(handle); err != nil {
			t.Error(err)
		}
	})
}

func TestEndToEndLockedSource(t *testing.T) {
	const sharingViolation = syscall.Errno(32)
	path := writeFile(t, fileFixture{dir: t.TempDir(), name: "app.json", body: `{"name":"old"}`})
	lockFile(t, path)
	if tree, err := readTree(t, path); tree != nil || !errors.Is(err, sharingViolation) {
		t.Fatalf("read a locked file: %v, %v", tree, err)
	}
	if err := applyEdits(t, path, Edit{KeyPath: []string{"name"}, Value: "new"}); !errors.Is(err, sharingViolation) {
		t.Fatalf("edit returned %v, want sharing violation", err)
	}
	if _, err := os.Stat(path + BackupSuffix); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected backup status: %v", err)
	}
}

func TestEndToEndLockedBackup(t *testing.T) {
	const original = `{"name":"old"}`
	dir := t.TempDir()
	path := writeFile(t, fileFixture{dir: dir, name: "app.json", body: original})
	backup := writeFile(t, fileFixture{dir: dir, name: "app.json" + BackupSuffix, body: "previous"})
	t.Run("locked", func(t *testing.T) {
		lockFile(t, backup)
		err := applyEdits(t, path, Edit{KeyPath: []string{"name"}, Value: "new"})
		if err == nil || !strings.Contains(err.Error(), "saving backup") {
			t.Fatalf("backup replacement returned %v", err)
		}
	})
	if readBack(t, path) != original || readBack(t, backup) != "previous" {
		t.Fatal("failed commit changed the input or the backup")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 2 {
		t.Fatalf("temporary files after failed commit: %v, %v", entries, err)
	}
}
