# Changelog

## pkg/graceful/v1.0.0-rc.2 (2026-12-26)

### Features

- build ShutdownError with NewShutdownError ([7445be4](https://github.com/yohimik/kit/commit/7445be465c684bc3ed78d80452d0836daa4a657e))
  The stage and signal are read through Stage and Signal, and a Watchx of
  the caller can build the same cause from ShutdownErrorOptions.


## pkg/graceful/v1.0.0-rc.1 (2026-12-25)

### Features

- name the signal in the shutdown cause and match context.Canceled ([518ad13](https://github.com/yohimik/kit/commit/518ad13d9c32760e51a13f81588971f6c7b5bcfc))
  The cause of a shutdown context is now a ShutdownError. It matches its
  stage and context.Canceled and carries the signal that started the stage.
  SoftSignal and HardSignal return the same signal from the subscription.


## pkg/graceful/v1.0.0-rc.0 (2026-12-24)

### Breaking Changes

- ignore repeated requests and cancel contexts on shutdown ([b5b4e8d](https://github.com/yohimik/kit/commit/b5b4e8d33b0da09e63160b00ceeef9c92d3044c7))
  Add Settings.IsRepeatIgnored, which discards every request after the
  first and keeps the process handlers installed until Close.
  Add WithSoftShutdown and WithHardShutdown for code that needs only a
  context.

- group subscription settings in Options ([50b1cf0](https://github.com/yohimik/kit/commit/50b1cf01318b00cf9e0bfae92854003fa9bb5eac))

- dispatch shutdown handlers through pubsub ([d9fe76c](https://github.com/yohimik/kit/commit/d9fe76c748f2ef562c7130bfcba46db2dba8154d))
  Use RegisterSoftHandler and RegisterHardHandler for callbacks. Use
  WatchSoftShutdown and WatchHardShutdown for channel reads.

### Features

- register soft and hard shutdown callbacks ([175e5d0](https://github.com/yohimik/kit/commit/175e5d02e9b9c89271006140c24f5cd7eeecb10a))
  Dispatch callbacks in registration order within each stage. Run the
  stages independently so a second signal can interrupt slow cleanup.
  Keep channel reads available and let callers join workers with Wait.

- broadcast soft and hard shutdown requests ([18ba8ec](https://github.com/yohimik/kit/commit/18ba8ec4838f6e7b5b2421a42c0e49619d5f28b8))
  Expose interrupt and termination notifications alongside both shutdown
  stages. Accept a caller-owned channel for deterministic tests.

### Fixes

- reuse the listener for hard shutdown handlers ([8e45486](https://github.com/yohimik/kit/commit/8e4548633e839a1e4853d61c2d82b4ebd9677689))
  Join both stages after releasing signal resources and expose a
  subscription interface for consumers and tests.

- reduce allocations for two-stage shutdown ([a57965c](https://github.com/yohimik/kit/commit/a57965cd6c93a4fb4c405ef92c546c639c1f8c37))
  Use a dedicated stop channel and compare both stages with a pair of
  cancelable contexts. Exercise concurrent close and parent cancellation.

### Dependencies

- [pubsub](https://github.com/yohimik/kit/releases/tag/pkg/pubsub/v1.0.0-rc.0): 0.0.0 -> 1.0.0-rc.0
