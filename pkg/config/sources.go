package config

import "context"

// Sources supplies optional layers above the file. Flags have highest priority.
type Sources struct {
	Environment EnvBindingx
	Flags       Overrides
}

// LoadSettings reads the configured file and environment, then applies the
// flags supplied to NewLoader. Each call returns a fresh tree.
func (l *Loader) LoadSettings(ctx context.Context) (*Tree, error) {
	l = l.loader()
	values, files, err := l.ReadSettings(ctx, l.opts.OverrideSettings.Path, Sources{
		Environment: l.opts.Dependencies.Environment,
		Flags:       l.opts.OverrideSettings.Flags,
	})
	if err != nil {
		return nil, err
	}
	return &Tree{Root: values, Files: files}, nil
}

// ReadSettings resolves the file and applies environment and flag overrides in
// order. It ignores the path and layers configured for LoadSettings.
// An empty path loads only the supplied layers. Files lists the active
// dependencies in read order, suitable for watch.Dependencies.Load.
func (l *Loader) ReadSettings(ctx context.Context, path string, sources Sources) (map[string]any, []string, error) {
	l = l.loader()
	if err := contextError(ctx); err != nil {
		return nil, nil, err
	}
	tree := &Tree{}
	if path != emptyPath {
		loaded, err := l.ReadTree(ctx, path)
		if err != nil {
			return nil, nil, err
		}
		tree = loaded
	}
	if sources.Environment == nil {
		return tree.Settings(l, sources.Flags), tree.Files, nil
	}
	if l.opts.Dependencies.Logger != nil && ctx != nil {
		ctx = WithLogger(ctx, l.opts.Dependencies.Logger)
	}
	env, err := sources.Environment.Overrides(ctx)
	if err != nil {
		return nil, nil, err
	}
	if err := contextError(ctx); err != nil {
		return nil, nil, err
	}
	// Sorting one merged map would let spelling or path depth decide which
	// source wins when two layers address the same key.
	settings := tree.Settings(l, env)
	l.opts.applyOverrides(settings, sources.Flags)
	return settings, tree.Files, nil
}
