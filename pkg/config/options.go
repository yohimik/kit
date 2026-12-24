package config

import "slices"

// EnvBindingOptions supplies environment keys, values and lookup rules.
type EnvBindingOptions EnvBinding

// NewEnvBinding snapshots the key and environment slices.
func NewEnvBinding(opts EnvBindingOptions) EnvBinding {
	opts.OverrideSettings.Keys = slices.Clone(opts.OverrideSettings.Keys)
	opts.Dependencies.Environ = slices.Clone(opts.Dependencies.Environ)
	return EnvBinding(opts)
}

// ShellOptions configures the interpreter for trusted conditions.
type ShellOptions Shell

// NewShell copies the supplied environment. Nil still inherits the process environment.
func NewShell(opts ShellOptions) Shell {
	opts.Env = slices.Clone(opts.Env)
	return Shell(opts)
}

// CgroupShellOptions configures the delegated parent and interpreter.
type CgroupShellOptions CgroupShell

// NewCgroupShell snapshots the shell environment for isolated conditions.
func NewCgroupShell(opts CgroupShellOptions) CgroupShell {
	opts.Dependencies.Shell = NewShell(ShellOptions(opts.Dependencies.Shell))
	return CgroupShell(opts)
}

// TreeOptions supplies parsed settings and their source files.
type TreeOptions Tree

// NewTree takes an independent copy of the parsed tree and file list.
func NewTree(opts TreeOptions) *Tree {
	if opts.Root != nil {
		opts.Root = cloneMap(opts.Root)
	}
	return &Tree{Root: opts.Root, Files: slices.Clone(opts.Files)}
}
