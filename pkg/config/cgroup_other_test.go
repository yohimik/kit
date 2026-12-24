//go:build !linux

package config

import (
	"errors"
	"os"
	"testing"
)

func TestEndToEndCgroupShellUnsupported(t *testing.T) {
	dir := t.TempDir()
	var evaluator Conditionx = CgroupShell{OverrideSettings: CgroupShellSettings{Parent: dir}}
	if ok, err := evaluator.Evaluate(t.Context(), "echo ran > marker", dir); ok || !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("unsupported isolation returned %t, %v", ok, err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatalf("unexpected files: %v, %v", files, err)
	}
}
