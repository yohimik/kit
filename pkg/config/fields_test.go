package config

import (
	"reflect"
	"testing"
)

func TestEveryFieldHasAKey(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value any
		table Fields
	}{
		{"appConfig", appConfig{}, appFields(&appConfig{})},
		{"flowConfig", flowConfig{}, flowFields(&flowConfig{})},
		{"areaConfig", areaConfig{}, areaFields(&areaConfig{})},
		{"hookConfig", hookConfig{}, hookFields(&hookConfig{})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			typ := reflect.TypeOf(tc.value)
			if typ.NumField() != len(tc.table) {
				t.Fatalf("%d fields against %d keys", typ.NumField(), len(tc.table))
			}
			for i := 0; i < typ.NumField(); i++ {
				name := Fold(typ.Field(i).Name)
				if _, ok := tc.table[name]; !ok {
					t.Errorf("field %s has no key %q", typ.Field(i).Name, name)
				}
			}
		})
	}
}

func TestEveryKeyFillsItsOwnField(t *testing.T) {
	sample := map[string]any{
		"name":        "n",
		"shell":       []any{"sh"},
		"concurrency": []any{1},
		"loglevel":    "warn",
		"strict":      true,
		"quiet":       true,
		"verbose":     true,
		"env":         map[string]any{"A": "1"},
		"custom":      map[string]any{"a": 1},
		"flow":        map[string]any{"build": []any{"b"}},
		"areas":       map[string]any{"libs": map[string]any{"path": "p"}},
		"hooks":       []any{map[string]any{"url": "u"}},
		"tags":        []any{"t"},
	}
	table := appFields(&appConfig{})
	for key := range table {
		if _, ok := sample[key]; !ok {
			t.Fatalf("the sample has nothing for %q", key)
		}
	}

	for key := range sample {
		var cfg appConfig
		if err := DecodeObject(map[string]any{key: sample[key]}, "", appFields(&cfg)); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		v := reflect.ValueOf(cfg)
		var filled []string
		for i := 0; i < v.NumField(); i++ {
			if !v.Field(i).IsZero() {
				filled = append(filled, v.Type().Field(i).Name)
			}
		}
		if len(filled) != 1 || Fold(filled[0]) != key {
			t.Errorf("%q filled %v, want exactly its own field", key, filled)
		}
	}
}
