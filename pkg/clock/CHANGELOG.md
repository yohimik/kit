# Changelog

## pkg/clock/v1.0.0-rc.2 (2026-12-26)

### Features

- take the mock start and the cache interval in OverrideSettings ([5b64202](https://github.com/yohimik/kit/commit/5b64202ffa826e573e9a0fc42ff5a8cff0fa3fe0))
  MockOptions and CachedOptions now hold MockSettings and CachedSettings,
  so every clock constructor follows the options convention.


## pkg/clock/v1.0.0-rc.1 (2026-12-25)

### Features

- add After and deadlines with a cause to the scheduler ([eef5481](https://github.com/yohimik/kit/commit/eef548161c2a44dabb42587800a80f7d0e5a0567))
  Schedulerx gains After, WithDeadlineCause and WithTimeoutCause on the
  system, cached and mock clocks.


## pkg/clock/v1.0.0-rc.0 (2026-12-24)

### Breaking Changes

- configure clocks through typed options ([50b1cf0](https://github.com/yohimik/kit/commit/50b1cf01318b00cf9e0bfae92854003fa9bb5eac))

### Features

- schedule timers, sleeps and deadlines on a clock ([9641eb6](https://github.com/yohimik/kit/commit/9641eb6bd6d39d4d4f9ffd7e04b31aab66c295bd))
  Add Schedulerx with Since, Until, Sleep, timers, tickers, AfterFunc and
  context deadlines. System and Cached wait on the system clock.
  Mock fires what Set and Advance pass, so tests control every wait.

- add system, cached and manually controlled clocks ([18ba8ec](https://github.com/yohimik/kit/commit/18ba8ec4838f6e7b5b2421a42c0e49619d5f28b8))
  Read time through one interface and compare exact, cached and frozen
  reads independently. Exercise refresh and cancellation under virtual time.

### Fixes

- coordinate cached clock refreshes with a sequence counter ([335fe58](https://github.com/yohimik/kit/commit/335fe58f5d99eadd0d6b97d7bce57b235862e827))
  Claim refresh and shutdown with compare-and-swap. Read extended
  timestamps from a stable generation and preserve single-load reads
  for packed timestamps. Release the writer before detaching the
  context callback.

  Exercise publication, counter rollover and concurrent close, and
  compare the same workloads against the previous mutex.

- publish cached clock samples without allocating on refresh ([2eff169](https://github.com/yohimik/kit/commit/2eff169f67a3ef90a85e591f1f4d88d901e3062c))
  Store seconds and nanoseconds in one atomic word. Preserve full time
  values outside the packed range and keep the existing one-shot timer.

  Exercise real timer expirations, concurrent publication and late
  callbacks. Compare forced refreshes and direct and interface reads
  against the previous cache implementations.

- refresh expired samples on demand ([8e45486](https://github.com/yohimik/kit/commit/8e4548633e839a1e4853d61c2d82b4ebd9677689))
  Keep cached reads atomic and share a single refresh across readers.
  Stop rearming the timer when idle and expose cache and mock contracts.
