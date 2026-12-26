package config

import (
	"context"
	"maps"
	"strconv"
)

const (
	objectTypeLabel     = "an object"
	documentLabel       = "the document"
	indexOpenDelimiter  = "["
	indexCloseDelimiter = "]"
)

// Setter decodes a value at the given key path.
type Setter func(val any, at string) error

// Fields maps folded keys to setters for a single destination.
type Fields map[string]Setter

// Small objects avoid allocating a second map for collision detection.
const foldScanKeyLimit = 8

// DecodeObject rejects unknown keys and case-insensitive duplicates. Null values leave known
// fields unchanged.
func DecodeObject(val any, at string, f Fields) error {
	m, ok := val.(map[string]any)
	if !ok {
		return Wants(at, objectTypeLabel)
	}
	var scratch [foldScanKeyLimit]string
	keys := sortKeysInto(m, scratch[:initialLength])
	if err := refuseFoldDuplicates(keys, at); err != nil {
		return err
	}
	for _, key := range keys {
		path := KeyPath(at, key)
		set, isKnown := f[Fold(key)]
		if !isKnown {
			return NewUnknownKeyError(UnknownKeyErrorOptions{OverrideSettings: UnknownKeyErrorSettings{Key: path}})
		}
		if m[key] == nil {
			continue
		}
		if err := set(m[key], path); err != nil {
			return err
		}
	}
	return nil
}

// Decode runs DecodeObject with the loader's diagnostics.
func (l *Loader) Decode(ctx context.Context, val any, at string, f Fields) error {
	if err := contextError(ctx); err != nil {
		return err
	}
	log := l.loader().logger(ctx)
	err := DecodeObject(val, at, f)
	if !log.Enabled(LevelDebug) {
		return err
	}
	if err != nil {
		log.Log(LevelDebug, EventDecodeFailed, Str(locationFieldKey, formatObjectPath(at)), Err(err))
		return err
	}
	log.Log(LevelDebug, EventDecodeDone, Str(locationFieldKey, formatObjectPath(at)), Num(keysFieldKey, len(f)))
	return nil
}

func refuseFoldDuplicates(keys []string, at string) error {
	if len(keys) <= foldScanKeyLimit {
		var folded [foldScanKeyLimit]string
		for i, key := range keys {
			fold := Fold(key)
			for j := firstIndex; j < i; j++ {
				if folded[j] == fold {
					return newFoldCollisionError(formatObjectPath(at), keys[j], key)
				}
			}
			folded[i] = fold
		}
		return nil
	}
	seen := make(map[string]string, len(keys))
	for _, key := range keys {
		fold := Fold(key)
		if prev, isDuplicate := seen[fold]; isDuplicate {
			return newFoldCollisionError(formatObjectPath(at), prev, key)
		}
		seen[fold] = key
	}
	return nil
}

// objectAt names the object a whole-object error is about. The root has no key
// path of its own, so it is named for what it is.
func formatObjectPath(at string) string {
	if at == rootKeyPath {
		return documentLabel
	}
	return at
}

// Merge copies embedded setters into the destination table, replacing matching keys.
func Merge(into, embedded Fields) Fields {
	maps.Copy(into, embedded)
	return into
}

// KeyPath joins a parent path and key for diagnostics.
func KeyPath(parent, key string) string {
	if parent == rootKeyPath {
		return key
	}
	return parent + DefaultKeyDelim + key
}

// IndexPath is the path of one element of the list at parent.
func IndexPath(parent string, i int) string {
	return parent + indexOpenDelimiter + strconv.Itoa(i) + indexCloseDelimiter
}
