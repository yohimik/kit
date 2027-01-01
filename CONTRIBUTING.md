# Contributing to Kit

Start with the README for the library you are changing.

## Running checks

Each library is an independent Go module. Use published Kit versions in `go.mod`.
Run Go commands from the module directory or use `go -C pkg/<name>` from the repository root.
Keep comparisons in the library’s `benchmarks` test package. Declare its dependencies in the library’s `go.mod`.

Use Docker and a Dispat build that supports named script groups, such as
[revision 8c9041d1d](https://github.com/yohimik/dispat/tree/8c9041d1d3383a2127c4155999f301ba9eb8b5ba).
The [CI setup](.github/actions/setup-dispat/action.yml) still pins v1.11.0-rc.23, which cannot load this configuration.
Run commands from the repository root. Use `dispat --help` for help. Running bare `dispat` starts a release.

```sh
# Run all five checks for packages with pending changes.
dispat run test

# Run all five checks for packages affected by the latest commit and their consumers.
dispat run test --since HEAD~1 --consumers --ignore-order

# Run all five checks for every package in a checkout with Git history.
dispat run test --since all --ignore-order

# Run a single check in one package.
dispat exec test:vet --for space:pkg --in pkg:config
dispat exec test:race --for space:pkg --in pkg:config
```

The [root configuration](dispat.yaml) selects the Docker image.
Define shared scripts once in [pkg/dispat.yaml](pkg/dispat.yaml). Keep shell commands short, POSIX-compatible and easy to read.
Use `set -eu` in multi-step scripts and quote variable expansions.

## Code style

### Common rules for all languages

Use small cohesive types, explicit dependencies, and abstractions at the boundary that needs them.
Apply a pattern when it solves a concrete problem. Do not add factories, wrappers, or inheritance-like
layers merely to give a pattern a name.

Write code a person understands by reading it. Names, small functions and plain control flow should
explain what the code does. Use comments only to explain why the code was written that way when the
reason is unclear from the code. A constraint, trade-off, workaround or applicable specification section
can justify a comment. Doc comments required for a published API and directives a tool reads are the
other exceptions. Keep every comment short and readable by someone new to the code.

Apply this to the code a change touches. Trim comments that only narrate the code you are changing.
Leave unrelated code and its comments alone.

#### Names, constants and errors

- Use explicit, descriptive names. The wider a name's scope, the more context it must carry.
  Package-level and exported names should be more descriptive than names used within a small local
  block. Avoid unexplained abbreviations and generic names such as `data` or `obj` when a domain name
  such as `keyPath` or `document` is available.
- Declare every literal value, including strings, numbers and booleans, as a named constant at package
  or module scope. Use the constant wherever that value is needed. Do not leave anonymous literals in
  implementation code. Give each constant a logical domain name. A name such as `Five` merely repeats
  the value.
- Include the value's kind or measurement unit in the constant name. Examples include
  `reloadTimeoutSeconds`, `maxEditBytes`, `expectedKeyCount` and `missingValueErrorFormat`.
  Follow Go's exported and unexported casing conventions. Preserve the unit in conversions so a reader
  can distinguish minutes, seconds and bytes at the use site.
- Explain what is wrong with the affected value or state. Include safe identifying context, as in
  `flag --port requires an integer` or `config file %q is unreadable: %w`. Messages such as
  `check failed`, `checking data failed` or `checking data is error` leave the problem unexplained
  and are unacceptable. Preserve the underlying cause without exposing credentials or secrets.
- Name variables, parameters, fields and data types primarily with nouns or noun phrases that describe
  what they hold or represent, such as `fileName`, `keyPath` or `editLocation`. Use plural nouns for
  collections, such as `files` or `overrides`.
- Reserve `i`, `j` and `k` for numeric loop counters or indexes. Name iterated values and map keys by
  their meaning, such as `file`, `key` or `optionName`.

#### Interfaces and type ownership

- Follow dependency inversion. Let the code that uses a dependency define the smallest interface
  it needs. Supply implementations through constructor options. Keep third-party types and setup
  in adapters or at the application entry point.
- Name behavioral interfaces with an adjective describing their capability or an `x` suffix, such as
  `Configurable` or `Loggerx`. Name implementations for their responsibility, such as `nopLogger`.
  Parameter structs follow the Go rules below.
- Keep types, interfaces, enums and related declarations in the same folder as the struct, component
  or module that owns their business logic. For example, watcher options belong in
  [config/watch](pkg/config/watch) even when other packages use them. Importing a type from multiple
  places does not by itself make it global.
- Put global types and models shared across independent parts of the application in a dedicated
  `types/` or `models/` folder only when there is no specific owning component or module. Reuse the
  existing folder for that purpose within the relevant project or package.

#### Functions and control flow

- Name action functions and methods with verbs, such as `ReadTree` or `ApplyEdits`.
- Name functions after the specific work they perform, such as `DecodeObject`, `formatObjectPath`
  or `ResolveEdit`. Do not use `Get` or `get` for a calculation, transformation or decision.
  For example, `getObjectPath` hides the formatting step. Reserve `Get` and `get` for retrieving
  an existing value, as `GetLogger` retrieves the logger from a context.
- Name boolean variables and predicates as questions. Use `Is` or `is` for a singular subject and
  `Are` or `are` for a plural subject. Examples include `IsSet`, `isEnabled`, `AreKeysUnique` and
  `areFilesReadable`. A lookup returning a value and a presence boolean keeps its action name,
  such as `LookupFold`.
- Preserve published APIs. Introduce a preferred name with a documented deprecated alias or forwarding
  function when a rename would break users. Required library and framework methods keep their contract
  names.
- Keep functions focused on one operation. Split a long function along meaningful validation, planning,
  execution or cleanup boundaries. Do not fragment a readable operation into trivial helpers just to
  lower its line count.
- When a decision needs branching, move it into a focused, named function that returns the result
  directly from each branch. Do not initialize a temporary variable and assign it separately in each
  branch.
- Prefer guard clauses and early `return` for invalid inputs, errors and completed cases. Keep the main
  path flat and omit `else` after a branch that returns.
- Use `continue` to skip irrelevant loop items and `break` as soon as the loop's work is complete.
  Prefer these exits over nested conditionals or flags that only track whether to stop. Preserve
  required cleanup on every exit path.
- Keep mutable state owned by one component. Bound concurrency, close response bodies and files,
  and stop timers and child processes on every exit path. Wait for child processes to exit.

### Go

#### Constructor options and dependency inversion

Every Go package follows the same constructor convention. Export one options struct per public
implementation and pass it by value, even when it has only one field. Keep a caller's
`context.Context` first and separate. Use ordinary parameters for operations on a constructed value.

Every exported struct that a caller constructs and that keeps unexported state has an exported
constructor that takes its options struct. This includes error types. Read its values through
methods, and never build it with a struct literal or with positional parameters. Three kinds of
struct are exempt: a plain data struct whose fields are all exported, such as `config.Tree`,
a log field built by a helper such as `logger.Str` or `config.Str`, and a handle that an
operation returns, such as `pubsub.Subscription`.

The options struct holds `OverrideSettings`, `Dependencies` or both. Leave out the half that has
nothing to hold, and leave the options struct empty when the implementation takes no input.

```go
type Options struct {
	OverrideSettings Settings
	Dependencies     Dependencies
}
```

- Put configurable values such as levels, timeouts and batch sizes in `Settings`. Decode files,
  environment variables and flags only into settings. These sources must never replace dependencies.
- Put clocks, writers, parsers and hooks in `Dependencies`. Use the smallest interface the consumer needs,
  such as `io.Writer` or `clock.Clockx`. Reuse an existing interface when it fits, or define one
  in the consuming package. Pass callbacks directly when a function is sufficient.
- Store the options together on the implementation. Apply defaults to the constructor's copy,
  fill only missing dependencies and preserve explicit settings and caller-owned resources.
  Document zero values and which inputs are copied or retained.
- Use keyed literals so adding an option leaves existing calls valid. Never put a value directly
  on the options struct. For additional implementations, prefix the exported types consistently, as in
  `EnvBindingOptions`, `EnvBindingSettings` and `EnvBindingDependencies`.
- An error type puts what it describes, such as a file, key or index, in settings and the wrapped
  error in `Dependencies.Cause`. An unexported helper may build it from short positional parameters.

See [logger](pkg/logger/output.go) for a constructor and [service](pkg/service/options.go) for
an example of passing dependencies between packages.

#### Types and functions

- Use ordinary Go composition.
- Name structs with nouns that describe their responsibility. Use Go's exported and unexported
  casing conventions.
- Start constructor names with `New` for exported functions or `new` for unexported functions,
  such as `NewLoader` or `newRecorder`.
- Name methods that convert a value to a specific type after the target type, such as
  `Level.String()` for a string conversion.
- Keep positional parameter lists short. Prefer at most two parameters and require a separate,
  descriptively named parameter struct when there are more than three. An optional `context.Context`
  does not count toward this limit. Keep it first and outside the struct. Construct parameter structs
  with named fields so adding a field does not change argument order at call sites.
- Return errors that identify the invalid value, unexpected state or unmet condition, together with
  safe context. Define error messages and format strings as named package-level constants. Wrap causes
  with `%w` when callers need to inspect them. Never ignore cleanup errors that could leave file
  contents, watcher state, a release lock or published state ambiguous.
- Pass the caller's context through cancellable work. Use a bounded detached context only for
  documented finalization that must survive cancellation.
- Format Go with `gofmt`.

#### Naming review and exceptions

Review exported predicates, behavioral interfaces and implementation types against the rules above.
Check that a predicate uses the appropriate question prefix, an interface describes a capability or
ends in `x`, and an implementation uses a concrete noun. Reviewers must also judge whether the noun
describes the type's actual responsibility.

Document each exception and its reason on the declaration. Use `//namingcheck:exempt <reason>` in
its doc comment, as in [config/log.go](pkg/config/log.go). Valid reasons include a method required
by an external contract such as `sort.Interface`, a method fixed by a cross-package interface, or a
deprecated alias or forwarder preserving a published API. Keep compatibility declarations together
in one file of the package.
For a temporary exception, begin the reason with `pending` and identify the review responsible for
the rename.

## Library behavior

- Keep parsing and decoding free of reflection. Use explicit field tables and typed setters.
- Preserve the difference between an omitted setting and an explicit false, zero, empty string or empty list. Only flags supplied by the caller produce overrides.
- Keep case-insensitive lookup, duplicate detection and error ordering deterministic. Test changes to reference resolution with real files.
- Keep the last good configuration after a failed reload. Respect cancellation and release file watches when the watcher closes.
- Use the caller’s logger. Use trace for individual operations, debug for decisions, info for outcomes, warn for recoverable conditions and error for failures. Include safe paths or key names. Never log credentials, raw flag values or complete environments.

## Tests and benchmarks

Add a regression test for each fix. Exercise success, failure and cancellation where applicable. Keep fixtures and expected results easy to compare.
Use `TestEndToEnd` as the prefix for integration tests.
The [test workflow](.github/workflows/tests.yml) runs one parallel job per suite.
On pushes and pull requests, `--since HEAD~1 --consumers` selects packages affected by the latest commit
and their transitive consumers. On a multi-commit push, only the tip commit determines selection.
Each suite uses `--ignore-order` to run selected packages concurrently up to the configured limit.
Checks use published Go modules, so they can start without waiting for other packages to finish.

Run `dispat exec coverage` from the repository root to reproduce the README badge.
The [coverage workflow](.github/workflows/coverage.yml) runs unit and end-to-end tests across all library modules
on pushes to `main`. It combines each module’s statement coverage into one profile and publishes the SVG to the `badges` branch.

The `test` script group runs `test:vet`, `test:unit`, `test:integration`, `test:race` and `build` in parallel.
Use `dispat run` or `dispat exec` with an individual script name to run a single check.
`test:integration` runs end-to-end tests, including the correctness checks for benchmark comparisons, without timing them.

`test:tinygo` builds and runs each package's smoke program in [internal/tinygo](pkg/logger/internal/tinygo) with the
upstream image pinned in the [root configuration](dispat.yaml). `test:tinygo:dispat` runs the same programs
with [Dispat's TinyGo fork](.github/Dockerfile.tinygo) using Docker Buildx. Keep its version and Linux
checksums in sync with Dispat's Aqua configuration. TinyGo cannot compile the test suites, so extend the
smoke program when a change must hold under TinyGo. The same program runs as an end-to-end test on Go.

```sh
dispat exec test:tinygo --for space:pkg --in pkg:logger
dispat run test:tinygo:dispat --since all --ignore-order
```

Keep benchmarks beside the code they measure. Use `b.ReportAllocs()` and retain allocation budgets.
Use `test:integration` to check comparison results and `test:benchmark` to time both library and comparison
benchmarks in Docker. Pass Go benchmark flags after `--` to adjust the sampling time or repetition count.

```sh
dispat run test:benchmark --since all
dispat exec test:benchmark --for space:pkg --in pkg:config -- -benchtime=250ms -count=5
```

Support speed or allocation claims with before-and-after measurements. Record the revisions, inputs, Go version, hardware and benchmark settings. Use identical workloads and report time and allocations per operation.

## Documentation and releases

Keep the [main README](README.md) focused on the package list. Put usage, examples and behavior changes in the relevant package README.
Report review findings and checks in the conversation or pull request. Keep standalone review reports out of the repository.

Maintainers start the [release workflow](.github/workflows/release.yml) from `main`. If Dispat finds releasable changes,
the same test workflow runs every suite with `--since all`. All suites must pass before release.
For each releasing module, `flow.test` runs the same `test` group. All five checks must pass before publication.
The publish stage writes the changelog, commits the module and pushes its `pkg/<name>/v<version>` tag
before dependent modules build. The final job fetches each published version into a clean consumer
module using the public Go proxy and builds it.
