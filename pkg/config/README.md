# config

The `config` package loads JSON, YAML, and TOML, combines files through `$ref`, and decodes the result into Go structs.
Callers can use its directory resolver to discover a configuration file and its editing API to update the file that
owns a value.

Decoding uses explicit field setters. The field table lists the accepted keys and needs no reflection.
The [flags module](../flags) provides a long-option parser and a pflag adapter.

## Install

```sh
go get github.com/yohimik/kit/pkg/config
```

Go 1.26 or later.

## Use

The zero value of `Loader` and a nil `*Loader` use the defaults. Use `NewLoader` to supply a reader,
parser table, environment lookup or logger. Pass `TreeReaderx` to code that only reads files and `SettingsReaderx`
to code that supplies sources on each read. `Loaderx` includes `LoadSettings`, discovery, editing and decoding.
`Treex` renders or clones a tree,
`Optionsx` supplies rendering options and `PreparedEditx` commits an edit.

In `config.Options`, put the path, parsed flags, reference rules and key delimiter in
`OverrideSettings`. Pass the reader, environment binding, parsers, condition evaluator,
clock and logger in `Dependencies`. The loader fills in missing defaults on its own copy.

Use `NewEnvBinding(EnvBindingOptions{...})`, `NewShell(ShellOptions{...})` and
`NewCgroupShell(CgroupShellOptions{...})` to copy the supplied key or environment slices.
An omitted environment inherits the process environment. An explicit empty slice stays empty.
`NewTree(TreeOptions{OverrideSettings: TreeSettings{Root: values, Files: files}})` copies a parsed tree and its source list.
It preserves the distinction between omitted and explicitly empty inputs.
Direct struct literals remain available for caller-owned inputs.

```go
l := config.NewLoader(config.Options{})

tree, err := l.ReadTree(ctx, "app.yaml")   // parse, follow every $ref
if err != nil {
    return err
}

var cfg Config
err = config.DecodeObject(tree.Settings(l, nil), "", configFields(&cfg))
```

`configFields` lists the accepted settings for `Config`. Write the table by hand or [generate it from a struct](#generate-field-maps).

```go
func configFields(dst *Config) config.Fields {
    return config.Fields{
        "name":     config.String(&dst.Name),
        "loglevel": config.String(&dst.LogLevel),
        "env":      config.StringMap(&dst.Env),
        "areas":    config.ObjectMap(&dst.Areas, areaFields),
    }
}
```

The table is keyed by each name's `Fold`, which is its ordinary lower case (ς keys as σ); a file spells a key however
it likes and the decode folds it to find the setter, so `logLevel` and `loglevel` both load. A key with no entry in the
table is a key the model has no field for, and that is the unknown-key refusal. This is structural rather than a check
somebody has to remember to run.

## Resolving

`Loader.Resolve` walks up from a directory looking for the caller's file names, which is what lets a command run from
inside a sub-folder and still load the project's configuration.

```go
path, root, err := l.Resolve(ctx, cwd, config.Resolver{
    Names:    []string{"app.json", "app.yaml", "app.toml"},
    Classify: config.MarkerClassify([]string{"areas"}, []string{"tasks"}),
    Owns:     config.FolderOwner("areas", "path"),
})
```

What a found file means is the caller's to decide, because a sub-folder may carry a configuration file of its own.
`Classify` places each file as a root, a candidate or a fallback; the ascent stops at the first root, remembers the
first of each of the others, and lets a root displace a remembered candidate only when `Owns` says the root claims the
folder that candidate was found in. The default probe stops at the first directory entry in priority order.
An unreadable file or a dangling symlink stops the search even if another name or an ancestor would load successfully.

The ascent parses every file it classifies. `Loader.ResolveTree` returns the chosen file's tree with its path and
root, so a program that loads the file next reads it and its references once. The tree is nil for a file that could
not be read; reading it again is what reports why.

## Composing with `$ref`

An object holding `$ref` is replaced by the file it names, resolved against the directory of the file that wrote it:

```yaml
areas:
  libs:  {$ref: ./shared/area.json}
  apps:  {$ref: ./shared/area.json, versioning: independent}
  both:  {$ref: [./base.json, ./overlay.json]}
```

- A referenced document becomes the value whole: an object, a list or a single value.
- Keys written beside the reference override what it brought in, in their own spelling.
- A reference naming several files reads them in order and merges: objects key by key with the later file winning,
  lists end to end. Files that disagree about what they hold are refused rather than guessed at.
- A file is never cached between positions, which is what makes a file appearing twice in one chain, and only that,
  a cycle. The error names every hop that closed it.
- Nesting is capped (`Settings.MaxRefDepth`, 32 by default), which catches the loops the chain check cannot see, such
  as two names for one file through a symlink.

`Tree.Files` is every file the tree was read from, in the order it was read. That is what a watch set is derived from,
and what a program prints when someone asks where a setting came from.

### Select files with shell conditions

Enable shell conditions only for trusted configuration files. Scripts run with the permissions of
the calling process and can read or change other files. Discovery can evaluate scripts in parent
directories, even when it ultimately chooses a different configuration.

```go
loader := config.NewLoader(config.Options{
    Dependencies: config.Dependencies{
        Condition: config.Shell{OverrideSettings: config.ShellSettings{Timeout: 2 * time.Second}},
    },
})
tree, err := loader.ReadTree(ctx, "app.yaml")
```

Use a condition as the value of `$ref` or as one entry in a list of references.

```yaml
server:
  $ref:
    if: '[ "$DEPLOY_STAGE" = production ]'
    then: [./shared.json, ./production.toml]
    elif:
      - if: '[ "$DEPLOY_STAGE" = staging ]'
        then: ./staging.yaml
      - if: |
          test -f ./preview.enabled || exit 1
          [ "$PREVIEW" = yes ]
        then: ./preview.yaml
    else: ./local.yaml
```

The loader checks the branches before running any condition in the list. Each `then` or `else`
names a file or a nonempty list of files. Quote single-line scripts so YAML reads them as strings.

- `if` runs first, followed by each `elif` in order. The first command to exit with status 0 selects
  its `then` branch. Status 1 tries the next condition. Other exit statuses fail the load.
- If nothing matches, the loader uses `else`. Omitting `else` makes an unmatched condition an
  `ErrRefTarget` error. A loader without a condition evaluator returns an error that matches both
  `ErrRefTarget` and `ErrConditionsOff` and ends with `script conditions are turned off`.
  Without an evaluator the loader does not look inside the object. It refuses it as a bad target in
  list order, so an earlier object is reported before a later bad entry.
- A refused value is a `*config.RefTargetError`. Its `RefKey()`, `Reason()` (`RefTargetInvalid`,
  `RefTargetEmptyList` or `RefTargetEntry`), `Index()` and `Cause()` describe the refusal. Each file on
  the way is a `*config.KeyError` with `File()` and `Key()`, and each followed reference is a
  `*config.RefError` with a `Target()`. An empty referenced file is a `RefError` caused by
  `ErrRefEmptyFile`. An application with its own wording rebuilds the chain from these values with
  `config.NewKeyError`, `config.NewRefError` and its own cause, as the [condition tests](conditional_test.go) do.
- A `KeyError`, `FileError` or `RefError` built without a cause prints `no cause was given` in its place.
- Every error type has a constructor that takes its options, such as
  `config.NewFileError(config.FileErrorOptions{...})`, and methods for its values: `FileError.Path()`,
  `RefChainError.Chain()` and `Depth()`, `UnknownKeyError.Key()`, `FoldCollisionError.At()`, `First()`
  and `Second()`, `NoConfigError.Dir()` and `Names()`. `Unwrap` returns the cause or the matching sentinel.
- Each test runs in a separate `sh -c` process in the directory of the file containing the reference.
  Only the exit status selects a branch. The loader discards stdout and stderr.
- `Shell.Path` defaults to `sh` on PATH. On Windows, install a POSIX shell and supply its path if
  necessary. `Shell.Env` defaults to the process environment. Set it to a slice of `KEY=value` strings
  to pass a specific environment. Flag and file overrides do not populate it.
- `Shell.Timeout` defaults to five seconds per command. Use a context deadline to bound the entire
  load. On completion or cancellation, the loader stops remaining processes in the shell's Unix
  process group or Windows job. Keep scripts in the foreground. A process that detaches from the
  group can outlive the load.

`Tree.Files`, `ResolveEdit` and the watcher use the chosen files. A merged edit remains ambiguous.
Reads, edit resolution and reloads can run the same condition again. Keep conditions repeatable.
Use `config.ConditionFunc` to supply a test evaluator without starting a process.

Environment overrides for ordinary settings use `EnvBinding`.

### Stop detached jobs on Linux

Use `config.CgroupShell` when a trusted condition may start a new session or process group.
Give it the absolute path of a writable [cgroup v2 subtree](https://docs.kernel.org/admin-guide/cgroup-v2.html)
delegated to the application. The ordinary `config.Shell` never checks or creates cgroups.

```go
shell := config.NewCgroupShell(config.CgroupShellOptions{
    OverrideSettings: config.CgroupShellSettings{Parent: "/sys/fs/cgroup/my-service/conditions"},
    Dependencies: config.CgroupShellDependencies{
        Shell: config.Shell{OverrideSettings: config.ShellSettings{Timeout: 2 * time.Second}},
    },
})
loader := config.NewLoader(config.Options{
    Dependencies: config.Dependencies{Condition: shell},
})
```

Each evaluation creates a private child under `Parent` and starts the shell directly in it.
On exit, timeout or cancellation the loader kills remaining jobs and removes the private
cgroup, including any nested cgroups created by the script. It leaves the parent and sibling
evaluations alone. Cleanup retries share a one-second deadline across the subtree.
`CgroupShellDependencies.Clock` takes precedence over the loader clock. Standalone evaluations use
the system clock by default. An independent timeout bounds retries even when the supplied
clock is frozen or moves backward.
If cleanup fails for one child, the loader continues removing other children within
that deadline and returns the errors. If cleanup fails during cancellation, callers
can use `errors.Is` to check for both causes.

The host must allow `clone3` with `CLONE_INTO_CGROUP` and provide writable `cgroup.kill`
files (Linux 5.14 or later). A read-only cgroup mount or a container policy that blocks
`clone3` prevents startup. If setup fails, the script does not run. On other platforms
`CgroupShell.Evaluate` returns `errors.ErrUnsupported`.

Conditions still run with the application's permissions. Keep configuration trusted.
A script with permission to move tasks outside the subtree or start work through another
service can leave processes beyond the loader's control.

## Decoding

`DecodeObject` is the object rules and nothing else: the value has to be an object, no two of its keys may fold
together, its keys are visited in sorted order so the first mistake reported is always the same one, a key the table
does not hold is unknown, and a key holding nothing says nothing.

The setters are the shapes a key can hold:

| Setter | Fills | Shorthands |
|---|---|---|
| `String`, `Int`, `Bool`, `BoolPtr` | a scalar field | any format's spelling of the value |
| `Strings`, `Ints` | a list | a scalar is the one-element list; a comma-separated string is the list |
| `StringMap`, `MapOf[T]` | a map of names to values | keys keep the case the file wrote |
| `RawMap` | a free-form block | nothing inside is a key the model has to know |
| `Object[T]` | an optional sub-object | allocated only when the file wrote one |
| `ObjectMap[T]`, `ObjectList[T]` | named entries, a list of objects | a lone object is the one-element list |

A setter is a `func(val any, at string) error`, so a key whose shape is your own is a closure you write. `MapOf` is the
setter to write a setter with: it carries the object rules and takes your reader for each value, which is how a map of
something the library has no shape for still gets them.

Integer setters reject fractions and values outside the platform's `int` range.
JSON numbers pass through `float64`. Quote integers that need more than 53 bits of precision.

The comma shorthand lives in `Strings` and `Ints` and nowhere else, which is what keeps a comma inside a shell command
the character the file wrote. This avoids the mistake a reflected decoder makes when the hook that lifts a scalar into
a list fires on a Go type and cannot see the key that produced it.

### Generate field maps

Put a directive in the package that declares the model. The generator ships with the config module.

```go
//go:generate go run github.com/yohimik/kit/pkg/config/cmd/configgen -type Config

type Config struct {
    Name     string `config:"displayName"`
    Env      map[string]string
    Limits   map[string]int
    Servers  map[string]Server
    Internal chan int `config:"-"`
}

type Server struct {
    Host string
    Port int
}
```

Run `go generate .` in that directory. Commit `config_fields.gen.go` with the model and regenerate it after changing the fields.
Use the generated function with the same decoder as a handwritten table.

```go
var dst Config
if err := config.DecodeObject(values, "", ConfigFields(&dst)); err != nil {
    return err
}
```

- `-type Config` creates `ConfigFields` and private tables for reachable structs in the same package.
  The generator reads the active non-test Go files. Use named fields and non-generic struct declarations.
- Exported fields use their Go name unless the tag supplies a name before the first comma.
  Use `config:"-"` to skip a field or `-tag json` to read JSON tags instead. Two names with the same `Fold` fail generation.
- The supported types are `string`, `int`, `bool`, `*bool`, `[]string`, `[]int`, local structs, pointers to those structs and
  slices of those structs. String-keyed maps can hold any of these types or further string-keyed maps.
  `map[string]any` and `map[string]interface{}` use `RawMap`. The decoder preserves the spelling of map entries.
- Use `config:",setter=setTimeout"` to select a local function for a field. For a field of type `T`,
  declare `func setTimeout(dst *T) config.Setter` in the same package. The generated table calls
  `setTimeout(&dst.Timeout)` for a field named `Timeout`. This also works for types without a built-in setter.
  Supply a name before the comma to rename the key. See the [service logger settings](../service/log_settings.go).
- The generator rejects missing or repeated setter names. The Go compiler checks the function signature.
  Unsupported types without a setter fail generation with the field name. Decoding uses no reflection.
- `-output fields.go` selects a file in the same directory. The generator only replaces its own output for the selected type.
  See the [consumer example](cmd/configgen/testdata) for recursive maps, references and overrides.

## Combine files, environment and flags

Configure the sources once when creating a loader. Each call to `LoadSettings` reads the file and resolves
references, applies the declared environment variables and then applies the explicitly supplied flags.

```go
binding := config.NewEnvBinding(config.EnvBindingOptions{
    OverrideSettings: config.EnvBindingSettings{Prefix: "APP_", Keys: []string{"server.port"}},
})
loader := config.NewLoader(config.Options{
    OverrideSettings: config.Settings{Path: "app.yaml", Flags: flagOverrides},
    Dependencies:     config.Dependencies{Environment: binding},
})
tree, err := loader.LoadSettings(ctx)
if err != nil {
    return err
}
```

`tree.Root` holds the merged settings. `tree.Files` lists the files in read order, including references.
An empty `Path` skips the file. An error returns a nil tree. The loader copies parsed flags at construction.
The environment binding reads the process environment on each load unless given a fixed `Environ` slice.

Pass the overrides returned by [flags](../flags) or its pflag adapter. Omitted flags leave earlier values in place.
An explicit false, zero, empty string or empty list replaces the earlier value. A flag can replace an entire
object even when the environment supplied a nested key. `Environment` accepts any `EnvBindingx` implementation.

Use `ReadSettings` when the path or bindings vary per call. This method uses only the supplied path and
sources, independent of the ones configured for `LoadSettings`. Its return values fit `watch.Dependencies.Load`.

```go
values, files, err := loader.ReadSettings(ctx, path, config.Sources{Flags: flagOverrides})
```

## Overrides

`Overrides` is a map from delimited key path to value, written over the settings once the tree has been rendered:

```go
settings := tree.Settings(l, config.Overrides{
    "logLevel":        "warn",
    "areas.libs.path": "elsewhere",
})
```

The value replaces whatever spelling the file used rather than sitting beside it. A file writing `logLevel` and an
override writing `loglevel` would otherwise be two keys the decode refuses as a collision, over a value the operator
passed correctly. This works at nested paths. When one override sets an object and another changes a key
inside it, `Settings` copies the object before applying the nested value. Callers can reuse the original overrides.

## Environment binding

Opt-in and closed: a binding names the keys it will accept.

```go
ov, err := config.EnvBinding{
    OverrideSettings: config.EnvBindingSettings{
        Prefix:   "APP_",
        Keys:     []string{"logLevel", "areas.libs.path"},
        IsStrict: true,
    },
}.Overrides(ctx)

if err != nil {
    return err
}
settings := tree.Settings(l, ov)
```

The derivation runs one way, from a declared key to a variable name, and never the other. Splitting a variable name
back into key levels is where an automatic binding has to guess whether `LOG_LEVEL` is `log.level` or `logLevel`, and
the guess is wrong for somebody. `IsStrict` makes a prefixed variable that no declared key answers to an error, which
turns a typo in a deployment manifest into a failure at startup. With strict mode off and warning logs disabled,
the loader skips unmatched variables without collecting or sorting their names.
An empty `Prefix` claims every variable. Without strict mode the binding then reports no unmatched variables,
so the rest of the process environment stays out of the logs. Strict mode with an empty prefix rejects any
variable that is not bound, which only suits a fixed `Environ` slice.

Use `ReadSettings` to apply flags after environment values, including when their key spelling or nesting differs.
`MergeOverrides` overlays exact keys only. When preparing a process environment, call `ValidateEnv` before
`EnvPairs`. It rejects empty names, names containing `=`, NUL bytes in names or values, reserved prefixes
and case-insensitive name collisions. Prefixes use the same Unicode folding rules as keys.

## Editing

The writers put one key back without disturbing the rest of the file. JSON is spliced, so every byte outside the
replaced span survives; YAML goes through a node tree that carries its comments, so it keeps them but may reflow; TOML
returns `ErrTOMLEdit` for a caller to render a paste-ready snippet with `RenderKeyTOML`.

```go
file, keyPath, err := l.ResolveEdit(ctx, path, []string{"areas", "libs", "path"})
if err != nil {
    return err
}
return config.ApplyEdits(ctx, file, []config.Edit{{KeyPath: keyPath, Value: []string{"pkgs"}}})
```

`ResolveEdit` follows the same references the loader did, so a configuration split across files is written where each
key is written and the reference itself survives the write. The previous bytes are saved beside the file with
`BackupSuffix`, and both writes are atomic through a temporary file, fsync, and rename. Reads may follow a filesystem
symlink, but an edit refuses a symlinked target before saving a backup; callers should edit the real file path. An edit
reads and writes regular files only: a named pipe, a device or a directory at the path is refused by its type before it
is opened, when the edit is prepared and again when it is committed, and a file larger than 16 MiB is refused.

`ResolveEdit` follows references at the document root and inside local overrides. It returns
`ErrRefCycle` if the path loops and `ErrRefDepth` if it exceeds `MaxRefDepth`.
Before following a reference, it checks the original JSON or YAML for duplicate keys along the
selected path. Repeated fields in a JSON condition return `ErrFoldCollision` before the command runs.
An edit to a local override skips the condition. `ResolveEdit` refuses to follow a reference from a
multi-document YAML stream.

If `Dependencies.Formats` replaces a parser, `ResolveEdit` uses that parser to locate references.
The parser must reject ambiguous keys in its own syntax. `ApplyEdits` still writes only JSON and YAML.

For YAML, use the key names returned by `ReadTree`. For example, an edit to `"42"` updates a key
written as `0x2a` and keeps its spelling. Trying to insert a literal `"0x2a"` beside that key returns
`ErrFoldCollision`. New top-level keys such as `"null"` stay strings. If an alias supplies a mapping key,
use the value of the anchored scalar as the key.

When editing one key, malformed JSON and multi-document YAML are refused. Each segment of the edit path
must have at most one case-insensitive match. If several keys match, the writer returns `ErrFoldCollision`
before writing a backup or changing the file. The 16 MiB limit applies to both the input and the rendered result.
Replacing a YAML value keeps its anchor and comments. An edit that would leave an unresolved alias fails before writing.
Both writers keep the type of an empty value: an empty or nil list writes `[]`, an empty or nil map writes `{}`, and
`nil` or a nil pointer writes `null`, which leaves the decoded field unchanged.

`PrepareEdits(ctx, config.PrepareOptions{OverrideSettings: config.PrepareSettings{Path: file, Edits: edits}})` lets callers preview whether
a batch can be rendered. Before writing the backup, `Commit`
checks that the file still exists with the original contents and permissions. Serialize writers across the
whole operation. Another writer can change the file between that check and the final rename.

## Logging

The events are what someone reads when a loader has gone quiet and then, one day, loaded the wrong file: which
directories the ascent tried and what it made of each, which files a `$ref` pulled in, how many overrides landed, which
key an edit was written to.

```go
type adapter struct{ log *slog.Logger }

func (a adapter) Enabled(l config.Level) bool { return a.log.Enabled(ctx, level(l)) }
func (a adapter) Log(l config.Level, event string, fields ...config.Field) { /* ... */ }

l := config.NewLoader(config.Options{Dependencies: config.Dependencies{Logger: adapter{log}}})
```

Use `WithLogger(ctx, log)` for a per-call logger. An explicit `Dependencies.Logger` takes precedence.
The loader checks `Enabled` before building fields or measuring load duration.
Loader and watcher events use only `KindString`, `KindInt`, `KindBool` and `KindError`.
`config.Any` remains available for caller-defined fields. An adapter that also handles
these fields can read `KindAny` through `Field.Value()`.

`Dependencies.Clock` accepts a [Kit clock](../clock) and defaults to `clock.System`. The loader also
passes this clock to a [cgroup shell](#stop-detached-jobs-on-linux) without its own clock. The duration in
`config.tree.loaded` measures the time between two readings, including reference resolution.
Use a mock clock for deterministic durations. Shell timeouts, the cleanup time limit and watch
debounce continue to run even when that clock is frozen.

## Watching

`config/watch` reloads when the files a configuration was read from change.

```go
w, err := watch.Start(ctx, watch.Options[Config]{
    OverrideSettings: watch.Settings{Debounce: 250 * time.Millisecond},
    Dependencies: watch.Dependencies[Config]{
        Load:     load, // returns the value and the files it came from
        OnUpdate: func(cfg Config) { current.Store(&cfg) },
    },
})
if err != nil {
    return err
}
defer w.Close()
```

It watches directories, not files: a config file is usually replaced rather than written in place, and a watch on the
file itself follows the old inode into the void. The watch set is derived from the files each load reports, so a
configuration composed through `$ref` watches every fragment, and a reload that changes which fragments are involved
moves the watches with it. `Start` returns an error if a required directory cannot be watched.
If a reload fails to read the configuration or install a new watch, `OnError` receives the error and the
previous value and watch set stay active. Callbacks run serially and must not call `Close`.

A reported file that is a symbolic link is followed: the watcher also watches the directory of its target and reloads
when the link, or a link it passes through in the same directory, starts pointing elsewhere. This covers a file linked
from another directory and the Kubernetes ConfigMap and Secret mount layout, which swaps a `..data` link beside the
file. `Files` still reports the paths the loader returned. A symlinked parent directory swapped from above is not
detected.

Pass `watch.Watcherx[T]` to consumers of the live value. A load that starts with no files creates no filesystem
watcher or persistent worker. If a successful reload drops the last file, the watcher releases its filesystem
resources and workers. The last value stays available and `Done` closes on cancellation or `Close`.
When shutdown interrupts a reload, cancellation alone is expected. Check the error from
`Close` for additional failures, such as a condition that could not clean up its cgroup.
This also works after the parent context has canceled the watcher.
A reload evaluates the conditions again. Changes to the process environment or to files read only
by scripts do not trigger a reload. Only the files reported by the loader and the targets of linked files are watched.

## Performance

Run the allocation checks, module benchmarks and comparisons from the repository root.

```sh
dispat exec test:unit --for space:pkg --in pkg:config
dispat exec bench --for space:pkg --in pkg:config
dispat exec compare --for space:pkg --in pkg:config
```

The fixtures use in-memory files except for directory discovery and writes.
`BenchmarkShellCondition` includes starting the shell. `BenchmarkReadSettings` and
`BenchmarkConditionalReference` use an injected condition to measure the loader separately.
The latter resolves a JSON reference beside an empty list or a list of 4,096 numbers.
`BenchmarkResolveEdit` measures reference lookup in JSON and YAML, both in a small document
and beside an unrelated list of 2,001 numbers. `BenchmarkApplyEdits` includes the backup and file replacement.
The [comparison suite](benchmarks) measures JSON loading and decoding against Viper and Koanf.

On Linux, set `KIT_TEST_CGROUP_PARENT` to an existing delegated directory to run the real
cgroup tests and compare both evaluators with the same shell command. The detached job tests
use `setsid`. Run these commands on the delegated host from the repository root.

```sh
export KIT_TEST_CGROUP_PARENT=/sys/fs/cgroup/my-service/conditions
go -C pkg/config test -race -count=1 -run '^TestEndToEndCgroup'
go -C pkg/config test -run '^$' -bench '^Benchmark((Cgroup)?ShellCondition|CgroupBackgroundJob)$' -benchmem -count=5
```

Without that variable, the tests that require delegation and both cgroup benchmarks skip.
The loader never reads this variable. `BenchmarkCgroupBackgroundJob` measures cleanup when
a condition exits with a background job still running.

## Compared to viper and koanf

Named here as the two libraries most Go programs reach for, and only to say what is different. Neither is a dependency
of this one.

- **`$ref` composition, and edits that follow it.** A configuration split across files loads as one document and is
  written back to the file that holds each key.
- **Keys keep their written case.** A lower-casing loader cannot carry an env layer, because `PATH` and `Path` are two
  variables. Names are matched case-insensitively at the lookup, where the two spellings actually meet.
- **Two spellings of one name in one object are refused.** Which of them a lookup found would otherwise be whatever the
  map iteration handed over.
- **Unknown keys are refused structurally.** There is no `ErrorUnused` to remember to switch on: a key with no setter
  has nowhere to go.
- **The first error is always the same error.** Keys are visited sorted, so a config with several mistakes fails the
  same way on every run and on every machine.
- **No reflection, and no `Get(key)`.** The config surface is a table you read; the result is your struct, typed. There
  is no dynamic lookup by string path, which is the feature this package deliberately does not have.
- **An empty object says nothing.** `autoVersion: {}` leaves an optional block nil rather than enabling it at its
  defaults, which is what lets a pointer sub-object mean "this layer did not speak".

## Not here today

- No remote providers such as etcd, Consul, or S3. `Dependencies.ReadFile` is the seam a caller reaches through, and a
  provider belongs in a module of its own rather than in this one's dependency list.
- No dotenv, INI or HCL. `Dependencies.Formats` takes a parser for any extension, so these are a caller's to register.
- No defaults or alias registration. Defaults belong to the struct the decode fills, before or after it runs; an alias
  is a second setter pointing at the same field. Both are non-goals rather than gaps.

## Dependencies

`gopkg.in/yaml.v3` and `github.com/pelletier/go-toml/v2`, for the two formats the standard library does not parse.
`github.com/fsnotify/fsnotify` is used only by `config/watch`, so a program that does not reload never links it.
`golang.org/x/sys` provides Linux cgroup filesystem checks and Windows job management.

## Licence

Config was adapted from [Dispat's MIT-licensed config module](https://github.com/yohimik/dispat/tree/48dea18d84b2b9ee654c9ebfb686c78105eacfc5/pkg/config), including its tests, allocation budgets and benchmarks.

MIT. See [LICENSE](./LICENSE).
