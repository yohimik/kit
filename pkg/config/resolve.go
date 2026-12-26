package config

import (
	"context"
	"errors"
	"os"
	"path/filepath"
)

const (
	rootClassName      = "root"
	candidateClassName = "candidate"
	fallbackClassName  = "fallback"
	directoryUnowned   = false
	directoryOwned     = true
)

// Class is what a file found during the ascent turns out to be.
type Class int

const (
	// ClassFallback marks a file to use only when no root or candidate exists.
	ClassFallback Class = iota
	// ClassCandidate marks a potential root that an owning ancestor can displace.
	ClassCandidate
	// ClassRoot is a file that can only be a root. The ascent stops there.
	ClassRoot
)

// String names the class as the resolve events spell it.
func (c Class) String() string {
	switch c {
	case ClassRoot:
		return rootClassName
	case ClassCandidate:
		return candidateClassName
	}
	return fallbackClassName
}

// Resolver defines file precedence and how to identify a configuration root.
type Resolver struct {
	// Names lists file names in descending priority.
	Names []string
	// Candidates can override the default filesystem probe. Only the first match is used.
	Candidates func(dir string) ([]string, error)
	// Classify defaults to treating every file as a root.
	Classify func(root map[string]any) Class
	// Owns determines whether a root can displace a closer candidate.
	Owns func(root map[string]any, rootDir, dir string) bool
}

// Resolve searches dir and its parents. A root wins over the nearest candidate
// only if it owns that directory. Unreadable files stop the search.
func (l *Loader) Resolve(ctx context.Context, dir string, r Resolver) (path, root string, err error) {
	found, err := l.ResolveTree(ctx, dir, r)
	return found.Path, found.Root, err
}

// Resolution is what the ascent found: the file to load, the directory it
// establishes as the root, and the tree the ascent parsed that file into.
type Resolution struct {
	Path string
	Root string
	// Tree is nil when the file could not be read, so that loading it is
	// where it fails.
	Tree *Tree
}

// ResolveTree returns the selected file and its parsed tree. An unreadable file has a nil
// tree.
func (l *Loader) ResolveTree(ctx context.Context, dir string, r Resolver) (Resolution, error) {
	l = l.loader()
	log := l.logger(ctx)
	var candidate, fallback Resolution
	for _, directory := range listAncestors(dir) {
		here, err := l.resolveAt(ctx, directory, r)
		if err != nil {
			return Resolution{}, err
		}
		if here.Path == emptyPath {
			continue
		}
		if here.Tree == nil {
			return reportResolution(log, here), nil
		}
		class := r.classify(here.Tree.Root)
		if log.Enabled(LevelTrace) {
			log.Log(LevelTrace, EventResolveStep, Str(directoryFieldKey, directory), Str(candidateFieldKey, here.Path),
				Str(classFieldKey, class.String()))
		}
		switch class {
		case ClassRoot:
			if candidate.Path != emptyPath && !r.isOwner(here.Tree.Root, directory, candidate.Root) {
				return reportResolution(log, candidate), nil
			}
			return reportResolution(log, here), nil
		case ClassCandidate:
			if candidate.Path == emptyPath {
				candidate = here
			}
		default:
			if fallback.Path == emptyPath {
				fallback = here
			}
		}
	}
	if candidate.Path != emptyPath {
		return reportResolution(log, candidate), nil
	}
	if fallback.Path != emptyPath {
		return reportResolution(log, fallback), nil
	}
	return Resolution{}, NewNoConfigError(NoConfigErrorOptions{OverrideSettings: NoConfigErrorSettings{Dir: dir, Names: r.Names}})
}

func (l *Loader) resolveAt(ctx context.Context, dir string, resolver Resolver) (Resolution, error) {
	if err := contextError(ctx); err != nil {
		return Resolution{}, err
	}
	names, err := resolver.candidates(dir)
	if err != nil {
		return Resolution{}, err
	}
	if err := contextError(ctx); err != nil {
		return Resolution{}, err
	}
	if len(names) == noEntries {
		return Resolution{}, nil
	}
	path := filepath.Join(dir, names[firstIndex])
	tree, err := l.ReadTree(ctx, path)
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return Resolution{}, err
	}
	// Keep unreadable files visible so loading reports the local error.
	return Resolution{Path: path, Root: dir, Tree: tree}, nil
}

func reportResolution(log Loggerx, result Resolution) Resolution {
	if log.Enabled(LevelDebug) {
		log.Log(LevelDebug, EventResolveDone, Str(pathFieldKey, result.Path), Str(rootFieldKey, result.Root))
	}
	return result
}

func listAncestors(dir string) []string {
	dirs := []string{dir}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return dirs
	}
	for parent := filepath.Dir(abs); parent != abs; parent = filepath.Dir(abs) {
		dirs = append(dirs, parent)
		abs = parent
	}
	return dirs
}

// candidates asks the resolver which files a folder offers, falling back to
// the plain "the name exists" probe when the caller gave none.
func (r Resolver) candidates(dir string) ([]string, error) {
	if r.Candidates != nil {
		return r.Candidates(dir)
	}
	// A dangling link is a local configuration error. Only a missing
	// directory entry permits falling back to a lower-priority name.
	for i, name := range r.Names {
		if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			return r.Names[i : i+singleTargetCount], nil
		}
	}
	return nil, nil
}

func (r Resolver) classify(root map[string]any) Class {
	if r.Classify == nil {
		return ClassRoot
	}
	return r.Classify(root)
}

func (r Resolver) isOwner(root map[string]any, rootDir, dir string) bool {
	if r.Owns == nil {
		return directoryUnowned
	}
	return r.Owns(root, rootDir, dir)
}

// MarkerClassify checks root keys before candidate keys. Lookup ignores case and skips null
// values.
func MarkerClassify(rootKeys, candidateKeys []string) func(map[string]any) Class {
	return func(root map[string]any) Class {
		for _, key := range rootKeys {
			if IsSet(root, key) {
				return ClassRoot
			}
		}
		for _, key := range candidateKeys {
			if IsSet(root, key) {
				return ClassCandidate
			}
		}
		return ClassFallback
	}
}

// FolderOwner matches directories by file identity. Each collection entry can name one path
// or a list.
func FolderOwner(collectionKey, pathKey string) func(map[string]any, string, string) bool {
	return func(root map[string]any, rootDir, dir string) bool {
		target, err := os.Stat(dir)
		if err != nil {
			return directoryUnowned
		}
		_, raw, _ := LookupFold(root, collectionKey)
		entries, ok := raw.(map[string]any)
		if !ok {
			return directoryUnowned
		}
		for _, raw := range entries {
			fields, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			_, rawPath, isFound := LookupFold(fields, pathKey)
			if !isFound {
				continue
			}
			paths, ok := readPaths(rawPath)
			if !ok {
				continue
			}
			if isListedDirectory(target, rootDir, paths) {
				return directoryOwned
			}
		}
		return directoryUnowned
	}
}

func isListedDirectory(target os.FileInfo, rootDir string, paths []string) bool {
	for _, path := range paths {
		if path == emptyPath {
			continue
		}
		info, err := os.Stat(filepath.Join(rootDir, filepath.FromSlash(path)))
		if err == nil && os.SameFile(info, target) {
			return directoryOwned
		}
	}
	return directoryUnowned
}

func readPaths(v any) ([]string, bool) {
	switch x := v.(type) {
	case string:
		return []string{x}, lookupHit
	case []any:
		out := make([]string, initialLength, len(x))
		for _, e := range x {
			s, ok := e.(string)
			if !ok {
				return nil, lookupMiss
			}
			out = append(out, s)
		}
		return out, lookupHit
	}
	return nil, lookupMiss
}
