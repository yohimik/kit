# Changelog

## pkg/pubsub/v1.0.0-rc.1 (2026-12-24)

### Fixes

- build and match function handlers under TinyGo ([46931c3](https://github.com/yohimik/kit/commit/46931c30bb0bf11428b8abb7cfebb6d9fddb9b34))
  TinyGo could not compile the hash/maphash import, and Unsubscribe never
  found a saved function there. Hash text keys with seeded FNV-1a and
  compare functions by their closure and code pointers on TinyGo.


## pkg/pubsub/v1.0.0-rc.0 (2026-12-24)

### Breaking Changes

- remove the Handler alias ([e700607](https://github.com/yohimik/kit/commit/e70060786f2dd367a54c144c64a983d2ea88791b))

- accept handler objects and function adapters ([8e45486](https://github.com/yohimik/kit/commit/8e4548633e839a1e4853d61c2d82b4ebd9677689))
  Bind handlers during registration and retain object identity only while
  pool writers can remove them. Keep dispatch allocation free.

- chain handler contexts and dispatch events by key ([98062ce](https://github.com/yohimik/kit/commit/98062cef105b69037d548c8db237b92c4527e15e))
  Return each updated context to the next handler and stop at the first
  error. Support frozen and mutable event pools with ordered delivery.

### Features

- expose options for event and pool constructors ([50b1cf0](https://github.com/yohimik/kit/commit/50b1cf01318b00cf9e0bfae92854003fa9bb5eac))
  Keep the zero values usable for direct registration.

- dispatch context-aware events to static and dynamic handlers ([d9fe76c](https://github.com/yohimik/kit/commit/d9fe76c748f2ef562c7130bfcba46db2dba8154d))
  Freeze static registrations at the first trigger. Publish dynamic updates
  as snapshots so handlers can replace or remove themselves during delivery.

### Fixes

- reuse the snapshot for unchanged function registrations ([d63496b](https://github.com/yohimik/kit/commit/d63496be83b360faa5bbce4a55945e17995c20bf))
  Avoid copying an active list when Replace receives the same saved
  function. Measure changed and unchanged replacements separately and
  cover closure identity and removal during failed delivery.

- speed up pubsub pool dispatch with typed keys and adaptive shards ([b67abc8](https://github.com/yohimik/kit/commit/b67abc810b675586e352c71b36feb0e8030c59fc))
  Use dedicated integer and string maps for frozen pools. Grow and shrink
  dynamic shards independently while readers keep their handler snapshots.
  Preserve the general key path and cover variable-key allocations, collisions
  and concurrent resize behavior.
