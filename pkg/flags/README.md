# flags

Parse long options into a map that can be passed directly to `config.Tree.Settings` or `config.MergeOverrides`.
Accept `flags.Setx` to inject a parser. The parser uses only the Go standard library. The pflag adapter lives in a separate package so programs using the native parser do not link pflag.

```go
set := flags.NewSet(flags.Options{OverrideSettings: flags.Settings{Flags: flags.Set{
    "log-level":   {Key: "logLevel"},
    "verbose":     {Kind: flags.Bool},
    "port":        {Key: "server.port", Kind: flags.Int},
    "concurrency": {Kind: flags.List},
}}})
overrides, rest, err := set.Parse(os.Args[1:])
```

- `NewSet` copies the definitions. With `flags.Options{}` the parser accepts no named options.
  Use a `flags.Set` literal directly when the caller owns the map for the lifetime of the parser.
- Option names omit the leading `--`. An empty `Key` uses the option name.
- Use `--port 8080` or `--port=8080`. Use the equals form for values beginning with `--`.
- A bare `--verbose` means true. Write `--verbose=false` to override a true value.
- Scalars use the last occurrence. Lists split on commas and accumulate across occurrences. `--concurrency=` clears the list.
- Parsing stops at the first positional argument or after `--`. The remaining arguments are returned in `rest`.
- A supplied option with an invalid `Kind` fails before the parser reads its value.
- An empty command line returns nil overrides. An error discards all partial results.

## Existing pflag or Cobra commands

Import `github.com/yohimik/kit/pkg/flags/pflagbind`. Given a parsed `*pflag.FlagSet` named `fs`, map config paths to registered flag names.

```go
bindings := pflagbind.NewBindings(pflagbind.Options{OverrideSettings: pflagbind.Settings{Names: pflagbind.Bindings{
    "concurrency": "concurrency",
    "logLevel":    "log-level",
    "logFormat":   "log-format",
}}})
settings := tree.Settings(loader, bindings.Overrides(fs))
```

Use `pflagbind.Bindingsx` for the mapping and `pflagbind.Boundx` for a bound set.
The adapter ignores missing and unchanged flags. It uses `Value.String()` for scalars and `SliceValue.GetSlice()` for lists, so `--concurrency 4,2` decodes through `config.Ints`. Treat returned lists as read-only because pflag can share its backing storage.

`NewBindings` copies the map of names. For repeated reads, call
`bound := bindings.Bind(pflagbind.BoundOptions{Dependencies: pflagbind.BoundDependencies{FlagSet: fs}})` once after registration, then call
`bound.Overrides()` after parsing. Rebind if the command replaces or adds flags. Read the set only while it is stable.

To pass a pflag set where a `flags.Setx` is expected, such as the `Flags` dependency of a [service](../service),
wrap it in a parser. Register flags before the first `Parse`.

```go
parser := pflagbind.NewParser(pflagbind.ParserOptions{
    OverrideSettings: pflagbind.ParserSettings{Names: pflagbind.Bindings{"logLevel": "log-level"}},
    Dependencies:     pflagbind.ParserDependencies{FlagSet: fs},
})
overrides, positional, err := parser.Parse(os.Args[1:])
```

- `Parse` calls `fs.Parse`, so pflag's rules for short options, interleaved arguments and `--` apply.
- It returns the overrides of every bound flag set so far and `fs.Args()`.
- A pflag error such as `pflag.ErrHelp` returns no overrides. A parser without a flag set returns the arguments unconsumed.

## Combine flags, environment variables and files

Import `context`, `github.com/yohimik/kit/pkg/config` and `github.com/yohimik/kit/pkg/flags`.
Pass arguments without the executable name. Explicit flags win over the environment, and both take precedence over the file.
Use `config.SettingsReaderx` when the caller supplies the loader.

```go
type Options struct {
    LogLevel    string
    Concurrency []int
}

func load(ctx context.Context, path string, args []string, dst *Options) error {
    cli, _, err := (flags.Set{
        "log-level":   {Key: "logLevel"},
        "concurrency": {Kind: flags.List},
    }).Parse(args)
    if err != nil {
        return err
    }
    loader := config.NewLoader(config.Options{})
    values, _, err := loader.ReadSettings(ctx, path, config.Sources{
        Environment: config.EnvBinding{
            OverrideSettings: config.EnvBindingSettings{
                Prefix: "APP_",
                Keys:   []string{"logLevel", "concurrency"},
            },
        },
        Flags: cli,
    })
    if err != nil {
        return err
    }
    return config.DecodeObject(values, "", config.Fields{
        "loglevel":    config.String(&dst.LogLevel),
        "concurrency": config.Ints(&dst.Concurrency),
    })
}
```

For example, `--concurrency 4,2` sets the integer list to `[4, 2]`. Omitting `--log-level` keeps `APP_LOGLEVEL` or the file's value.

## Performance

Run the parsing and binding benchmarks from the repository root.

```sh
dispat exec bench --for space:pkg --in pkg:flags
dispat exec compare --for space:pkg --in pkg:flags
```

The [comparison suite](benchmarks) measures command-line parsing and override construction against Go's flag and pflag.
