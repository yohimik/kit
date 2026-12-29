# Changelog

## pkg/config/v1.0.0-rc.3 (2026-12-29)

### Fixes

- print an error built without a cause instead of panicking ([e23a530](https://github.com/yohimik/kit/commit/e23a53076df3dd7ed54f24f8979a59ca65d2804d))
  KeyError, FileError and RefError dereferenced a nil cause in Error. A
  helper that rewords a chain and returns nil now prints "no cause was
  given" in its place.


## pkg/config/v1.0.0-rc.2 (2026-12-26)

### Features

- build every error type and flat option through its options ([3bb5ad2](https://github.com/yohimik/kit/commit/3bb5ad2c0510e15cfe0c0d895bb45126c6ec2493))
  FileError, KeyError, RefChainError, UnknownKeyError, FoldCollisionError,
  NoConfigError, RefTargetError and RefError get New constructors that take
  OverrideSettings and, where it wraps a cause, Dependencies, and their values are read through
  methods. Shell, NewTree and PrepareEdits take their values in
  OverrideSettings.

### Dependencies

- [clock](https://github.com/yohimik/kit/releases/tag/pkg/clock/v1.0.0-rc.2): 1.0.0-rc.1 -> 1.0.0-rc.2


## pkg/config/v1.0.0-rc.1 (2026-12-25)

### Features

- report a refused $ref value and its file as typed errors ([e6cc9a9](https://github.com/yohimik/kit/commit/e6cc9a915a3f015735fbe0316ebc3ca72af11878))
  RefTargetError carries the reason, the entry index and an optional cause,
  and RefError names the followed reference, so an application can word a
  refusal itself. Without a condition evaluator an object under $ref is
  refused in list order as a bad target that also matches ErrConditionsOff.
  The printed texts are unchanged.

### Dependencies

- [clock](https://github.com/yohimik/kit/releases/tag/pkg/clock/v1.0.0-rc.1): 1.0.0-rc.0 -> 1.0.0-rc.1


## pkg/config/v1.0.0-rc.0 (2026-12-24)

### Breaking Changes

- remove the deprecated Logger alias ([e700607](https://github.com/yohimik/kit/commit/e70060786f2dd367a54c144c64a983d2ea88791b))
  Drop notes about development APIs that no release contains.

- separate settings from runtime dependencies ([623cac1](https://github.com/yohimik/kit/commit/623cac14b726d5d00e72811610655380414bc5c2))
  Group loader, environment binding, cgroup shell and watcher options.

- load configured file, environment and flag settings ([51fd41e](https://github.com/yohimik/kit/commit/51fd41e4bffa04e483cbc92f22c343092db80962))
  Read a fresh tree with the configured sources on each call. Copy
  parsed flag values so editing one result cannot change later loads.

- expose construction options for config values ([50b1cf0](https://github.com/yohimik/kit/commit/50b1cf01318b00cf9e0bfae92854003fa9bb5eac))
  Copy environment slices and parsed trees while preserving omitted
  and explicitly empty inputs.

- select reference files with ordered shell conditions ([34942c9](https://github.com/yohimik/kit/commit/34942c9f0a01c413b2e41013398eb38c0f4b0203))
  Evaluate if and elif scripts in the directory containing the reference.
  Use the first matching then branch or the optional else branch. Validate
  the branches before execution and reject duplicate JSON condition fields.

  Keep execution opt-in. Honor cancellation and per-command timeouts, and
  allow callers to inject an evaluator for tests. Cover discovery, edits,
  reloads and failures with integration tests.

- select references by environment and load layered settings ([8e45486](https://github.com/yohimik/kit/commit/8e4548633e839a1e4853d61c2d82b4ebd9677689))
  Resolve only the chosen files for reads, edits and watches. Apply flags
  after environment overrides and skip file workers for fileless loads.

### Features

- measure load durations with a Kit clock ([0490de6](https://github.com/yohimik/kit/commit/0490de644a0ca56ba363b7ed7d7775069fb5570a))
  Accept Clock in loader options and preserve diagnostics for reads
  starting at the zero time. Keep cleanup on the system clock.

- generate field maps with custom setters ([2a32102](https://github.com/yohimik/kit/commit/2a32102b872904db3f5ade5e9fd0bf2da9749f3c))
  Resolve setter tags to local functions and reject missing or
  duplicate setters before replacing generated files.

- generate config field maps from Go structs ([2dd8c0e](https://github.com/yohimik/kit/commit/2dd8c0ec15f8405985d796babd5342e261396518))
  Build typed setter tables from local models and struct tags.
  Validate folded names and generated output ownership. Exercise a
  consumer with recursive maps, layered settings and file references.

- isolate Linux shell conditions with cgroup v2 ([ebdb4ba](https://github.com/yohimik/kit/commit/ebdb4ba91712075f0a0644add6f063cf7f0094df))
  Add CgroupShell as an opt-in condition evaluator. Start the shell
  directly in a private child of a delegated cgroup and stop remaining
  tasks on exit or cancellation. Fail closed if placement is unavailable.

  Cover detached sessions, concurrent evaluations, setup failures and
  cleanup. Document delegation and benchmark both shell evaluators.

- move library ([f3bcc11](https://github.com/yohimik/kit/commit/f3bcc1109d502c454749c10a52eb94d896eef942))

### Fixes

- name no Go option when script conditions are off ([15f0037](https://github.com/yohimik/kit/commit/15f00378c2788619bcded8f150b716c78618378b))
  A file using a condition on a loader without an evaluator reported
  "script conditions require Options.Dependencies.Condition". The error
  now ends with "script conditions are turned off" and matches
  ErrConditionsOff.

- keep an unprefixed environment out of warning logs ([7670eb4](https://github.com/yohimik/kit/commit/7670eb411013f295944f21b04c461bf5f93e765c))
  An empty prefix made every other process variable an unmatched warning,
  naming the whole environment in the logs. Report unmatched variables
  without a prefix only in strict mode.

- follow configuration files reached through symlinks ([4dba052](https://github.com/yohimik/kit/commit/4dba052d90c6faf1c63e10c7904226f122aca0af))
  Watch the target directory of a linked file and reload when a link starts
  pointing elsewhere, so Kubernetes ConfigMap and Secret updates and edits
  to a file linked from another directory are picked up.

- write null and empty objects in JSON edits ([ea77903](https://github.com/yohimik/kit/commit/ea779031b23a765ba3aa1a81ea8248eb1f923f33))
  JSON edits wrote [] for every value that marshals to null. Write {} for a
  nil map and null for nil or a nil pointer, as the YAML writer does, so a
  map stays an object and null leaves the decoded field unchanged.

- pass the configured clock through cgroup cleanup ([26ea5f4](https://github.com/yohimik/kit/commit/26ea5f416b70c74477baa2a5e54c36bdd7e2c7f6))
  Inherit the loader clock unless a shell supplies its own. Use one
  deadline for the subtree and bound retries independently when the
  clock stops or moves backwards. Keep shared evaluators unchanged.

- preserve cgroup paths and watcher cleanup failures ([cf3bfab](https://github.com/yohimik/kit/commit/cf3bfaba849ed9a9a25ed64ca81f883e60b18642))
  Keep the same kernel path resolution for cgroup creation, control
  files and nested cleanup when a parent path traverses a symlink.
  Check that cancellation actually matches before treating a group
  of errors with no causes as ordinary watcher shutdown.

  Cover both failures with new regression cases.

- report cleanup failures during watcher shutdown ([8076418](https://github.com/yohimik/kit/commit/80764184e87ce073be9413435eb0a04e4bc02130))
  Preserve reload errors alongside filesystem shutdown errors. Treat
  cancellation alone as normal even through wrapping and joined errors.

  Continue removing independent child cgroups when one fails, within
  the shared cleanup deadline. Cover both failure paths in integration
  tests and document what callers can expect from Close.

- remove nested cgroups and preserve cleanup errors ([5651ba3](https://github.com/yohimik/kit/commit/5651ba31f5f1c4fd382662884150243c63c8d0fe))
  Remove child cgroups left by condition helpers after stopping their
  tasks. Bound retries across the subtree and skip directory scans for
  ordinary shell exits. Preserve cleanup failures alongside cancellation.

  Cover nested workers, siblings, cleanup boundaries and joined errors.
  Document the lifecycle and benchmark background job cleanup.

- stop background jobs when shell conditions finish ([bed9c60](https://github.com/yohimik/kit/commit/bed9c607e3715cdd58ec256855c55543bc63f27e))
  Close each Unix process group or Windows job on every shell exit.
  Preserve condition results and propagate cleanup failures. Exercise
  success, false, failure and timeout with real background commands.

  Skip reference traversal in plain JSON and avoid decoding values twice
  when the built-in decoder accounts for every key. Keep strict checks
  for ambiguous inputs and add allocation tests and benchmarks.

- respect replacement parsers when resolving edit targets ([71e36f3](https://github.com/yohimik/kit/commit/71e36f3b6df240a32908a4cf4c412ff0d6bf332f))
  Keep the YAML nodes from the first parse for ownership checks.
  Avoid rescanning simple JSON references with the token decoder
  when every literal key on the selected path is unique.

  Cover parser overrides, ambiguous references, fallback paths and
  whole-document YAML targets. Add benchmarks and allocation budgets
  for reference resolution.

- reject ambiguous references before resolving edit targets ([5435b64](https://github.com/yohimik/kit/commit/5435b645aaf770fb7aac32d5e39580041a81c47c))
  Check the original JSON and YAML keys before following a reference.
  Catch duplicates lost during map decoding, including selector cases
  and keys supplied by YAML merges. Refuse multi-document sources.

  Match YAML key aliases by their decoded value and protect numeric
  keys from conflicting string insertions. Cover these cases with
  file-based integration tests and document the editing rules.

- resolve edits safely across YAML keys and reference cycles ([6b78e91](https://github.com/yohimik/kit/commit/6b78e911788979f329b83cc1a44785b4dbe0e7a5))
  Use the same reference chain checks for reads and edits. Reject
  ambiguous normalized keys and preserve literal YAML keys on insertion.

  Exercise discovery, layered decoding, failed writes, cancellation and
  watcher retargeting through end-to-end tests.

- protect edit targets and release idle file watchers ([d63496b](https://github.com/yohimik/kit/commit/d63496be83b360faa5bbce4a55945e17995c20bf))
  Reject ambiguous edit paths and oversized results before writing.
  Stop discovery at a broken preferred link. Validate process variables
  consistently and skip unused warning data during environment binding.

  Retire filesystem workers and release callbacks when a successful
  reload drops the last file. Keep the last value available after shutdown.

- preserve configuration and watches when updates fail ([a57965c](https://github.com/yohimik/kit/commit/a57965cd6c93a4fb4c405ef92c546c639c1f8c37))
  Reject stale edits, invalid input and out-of-range integers. Resolve
  edits through root and nested references, preserve YAML anchors and
  keep the last good watch set when adding a directory fails.

### Dependencies

- [clock](https://github.com/yohimik/kit/releases/tag/pkg/clock/v1.0.0-rc.0): 0.0.0 -> 1.0.0-rc.0
