//go:build !race

package config

import (
	"path/filepath"
	"testing"
)

const (
	allocationRunCount = 100
	settingsRunCount   = 50
)

// Keep results live to prevent compiler elimination.
var (
	allocTree     *Tree
	allocSettings map[string]any
	allocConfig   appConfig
	allocOv       Overrides
	allocString   string
)

// Allow for small allocation differences between Go releases.
func TestAllocationBudget(t *testing.T) {
	ctx := t.Context()

	small := newBenchmarkLoader(map[string]string{benchmarkJSONPath: renderBenchmarkDocument("json", smallKeyCount)})
	dir := t.TempDir()
	jsonPath, yamlPath := filepath.Join(dir, "app.json"), filepath.Join(dir, "app.yaml")
	editJSON := newEditBenchmarkLoader(jsonPath, `{"db":{"$ref":"db.json"},"local":"here"}`)
	editYAML := newEditBenchmarkLoader(yamlPath, "db: {$ref: db.json}\nlocal: here\n")
	editKeys := []string{"db", "port"}
	conditional := newConditionBenchmarkLoader(jsonPath, 0)
	files, chainPath := buildBenchmarkChain(8)
	chain := newBenchmarkLoader(files)

	l := NewLoader(Options{})
	flat := &Tree{Root: buildBenchmarkTrees()["flat"]}
	hollow := &Tree{Root: buildBenchmarkTrees()["empty-objects"]}
	decodeSmall := buildDecodeFixtures()["small"]
	decodeFull := buildDecodeFixtures()["full"]

	binding := EnvBinding{
		OverrideSettings: EnvBindingSettings{Prefix: "APP_", Keys: []string{"name", "logLevel"}},
		Dependencies:     EnvBindingDependencies{Environ: []string{"APP_NAME=n", "APP_LOGLEVEL=warn", "PATH=/usr/bin"}},
	}

	var operationErr error
	cases := []struct {
		name   string
		budget float64
		run    func()
	}{
		{
			name:   "ReadTree/json/small",
			budget: 73, // parser, resolver and file list
			run:    func() { allocTree, operationErr = small.ReadTree(ctx, benchmarkJSONPath) },
		},
		{
			name:   "ReadTree/refDepth8",
			budget: 233, // nine files with nested references
			run:    func() { allocTree, operationErr = chain.ReadTree(ctx, chainPath) },
		},
		{
			name:   "ReadTree/conditional",
			budget: 45,
			run:    func() { allocTree, operationErr = conditional.ReadTree(ctx, jsonPath) },
		},
		{
			name:   "ResolveEdit/json",
			budget: 34,
			run:    func() { _, _, operationErr = editJSON.ResolveEdit(ctx, jsonPath, editKeys) },
		},
		{
			name:   "ResolveEdit/yaml",
			budget: 105,
			run:    func() { _, _, operationErr = editYAML.ResolveEdit(ctx, yamlPath, editKeys) },
		},
		{
			name:   "Settings/flat",
			budget: 6, // output map and path buffer
			run:    func() { allocSettings = flat.Settings(l, nil) },
		},
		{
			name:   "Settings/emptyObjects",
			budget: 6, // a hundred pruned branches leave nothing behind
			run:    func() { allocSettings = hollow.Settings(l, nil) },
		},
		{
			name:   "Decode/small",
			budget: 22, // the fields table and its closures
			run: func() {
				allocConfig = appConfig{}
				operationErr = DecodeObject(decodeSmall, "", appFields(&allocConfig))
			},
		},
		{
			name:   "Decode/full",
			budget: 514, // every nested table and every filled slice
			run: func() {
				allocConfig = appConfig{}
				operationErr = DecodeObject(decodeFull, "", appFields(&allocConfig))
			},
		},
		{
			name:   "EnvBinding",
			budget: 9, // the name table, the overrides, the derived names
			run:    func() { allocOv, operationErr = binding.Overrides(ctx) },
		},
		{
			name:   "Fold/alreadyLower",
			budget: 0, // the fast path returns the string that went in
			run:    func() { allocString = Fold("loglevel") },
		},
	}

	for _, tc := range cases {
		got := testing.AllocsPerRun(allocationRunCount, tc.run)
		if operationErr != nil {
			t.Fatalf("%s: %v", tc.name, operationErr)
		}
		if got > tc.budget {
			t.Errorf("%s: %.0f allocs/op, budget %.0f", tc.name, got, tc.budget)
		}
	}
}

// A flat tree should allocate for its map, independently of leaf count.
func TestSettingsDoesNotAllocatePerLeaf(t *testing.T) {
	l := NewLoader(Options{})
	count := func(n int) float64 {
		root := make(map[string]any, n)
		for i := 0; i < n; i++ {
			root[formatBenchmarkKey(i)] = "value"
		}
		tree := &Tree{Root: root}
		return testing.AllocsPerRun(settingsRunCount, func() { allocSettings = tree.Settings(l, nil) })
	}

	small, large := count(smallKeyCount), count(largeKeyCount)
	if large > small+8 {
		t.Errorf("%.0f allocs for %d leaves against %.0f for %d: the count grows with the leaves",
			large, largeKeyCount, small, smallKeyCount)
	}
}

func TestUnmatchedEnvironmentAllocations(t *testing.T) {
	ctx := t.Context()
	binding := EnvBinding{
		OverrideSettings: EnvBindingSettings{Prefix: "APP_", Keys: []string{"name"}},
		Dependencies:     EnvBindingDependencies{Environ: []string{}},
	}
	measure := func() float64 {
		return testing.AllocsPerRun(allocationRunCount, func() {
			if values, err := binding.Overrides(ctx); values != nil || err != nil {
				t.Fatalf("unexpected result: %v, %v", values, err)
			}
		})
	}
	empty := measure()
	for range benchmarkEnvKeyCount {
		binding.Dependencies.Environ = append(binding.Dependencies.Environ, "APP_OTHER=unused")
	}
	if got := measure(); got > empty {
		t.Errorf("ignored variables increased allocations from %.0f to %.0f", empty, got)
	}
}
