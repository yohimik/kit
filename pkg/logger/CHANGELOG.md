# Changelog

## pkg/logger/v1.0.0-rc.3 (2026-12-29)

### Fixes

- avoid field list allocations for disabled Trace and Debug calls ([dacbdb6](https://github.com/yohimik/kit/commit/dacbdb6cb5a3b76425d7dfcf35bc23daf086eec8))
  Keep the built-in Any encodings and both JSON field orders under test.
  Use clock rc.2 for standalone builds and tests.


## pkg/logger/v1.0.0-rc.2 (2026-12-25)

### Features

- format time fields with TimeFormat and keep reserved keys ([5592797](https://github.com/yohimik/kit/commit/55927974dc768d275b4dd33ada4633e05b348f0f))
  Time fields follow Settings.TimeFormat in every format. A field keyed
  time, level or message is written under fields. and its key and is no
  longer dropped. IsEmptyMessageOmitted leaves an empty message out of
  JSON. Stringer and Errs write text and error lists, also through Any.
  The default failure report now includes the error.

### Dependencies

- [clock](https://github.com/yohimik/kit/releases/tag/pkg/clock/v1.0.0-rc.1): 1.0.0-rc.0 -> 1.0.0-rc.1


## pkg/logger/v1.0.0-rc.1 (2026-12-24)

### Features

- add lazy fields and a fields-first JSON order ([31f8c4d](https://github.com/yohimik/kit/commit/31f8c4d0b9a03b270352dce97f06824bde94b047))
  Add Lazy, which builds a value only for an enabled level, and
  Settings.AreFieldsFirst, which writes level, fields, time and message.

### Fixes

- leave nil errors and empty traces out of events ([31f8c4d](https://github.com/yohimik/kit/commit/31f8c4d0b9a03b270352dce97f06824bde94b047))
  Err(nil) and NamedErr(key, nil) wrote "error":null and replaced an
  inherited error. They now add nothing, as zerolog does. An automatic
  stack field is skipped when the toolchain reports no frames, which
  TinyGo rendered as " .:0".


## pkg/logger/v1.0.0-rc.0 (2026-12-24)

### Breaking Changes

- add pretty output, time layouts and stack-free wrapping ([7be4c2a](https://github.com/yohimik/kit/commit/7be4c2a8693e3f1b0f6dfe236e2f6a10bd635921))
  Add FormatPretty for terminals with Settings.IsColorOmitted.
  Add Settings.TimeFormat to choose the timestamp layout of one logger.
  Add WrapSettings.IsStackOmitted so a wrapped backend receives error
  events without an automatic stack field.

- remove the Config alias ([e700607](https://github.com/yohimik/kit/commit/e70060786f2dd367a54c144c64a983d2ea88791b))

- group logger settings and dependencies ([623cac1](https://github.com/yohimik/kit/commit/623cac14b726d5d00e72811610655380414bc5c2))
  Apply defaults to a private copy and test reuse across loggers.

- read timestamps through clock.Clockx ([0490de6](https://github.com/yohimik/kit/commit/0490de644a0ca56ba363b7ed7d7775069fb5570a))
  Use the system clock by default. Keep batch deadlines independent
  of the timestamp source.

- name the stack option IsStackOmitted ([51fd41e](https://github.com/yohimik/kit/commit/51fd41e4bffa04e483cbc92f22c343092db80962))

- configure backend wrappers through WrapOptions ([50b1cf0](https://github.com/yohimik/kit/commit/50b1cf01318b00cf9e0bfae92854003fa9bb5eac))
  Keep Config as an alias of Options for the built-in logger.

### Features

- add list, byte, hex and named error fields ([27674d2](https://github.com/yohimik/kit/commit/27674d208798a33fa1052520da2bb1a924e4f728))
  Add Strs, Bytes, Hex and NamedErr. Document guarding an expensive
  field with IsEnabled.

- log fatal events and trace errors ([62b3f0c](https://github.com/yohimik/kit/commit/62b3f0c05d48452786a1d73c48032537c486918e))
  Capture the logging site or preserve a failure site with WithStack.
  Flush pending events before Fatal exits. Keep Log non-exiting for
  callers that own shutdown. Test wrapped nil errors and cyclic causes.

- batch encoded events across child loggers ([0f99601](https://github.com/yohimik/kit/commit/0f996013fbd8a77f6d5d9e694977b644415ad6a0))
  Flush by event count, byte limit, timer or explicit request. Share
  the pending batch across children and report short writes outside
  the output lock.

- write structured events through a replaceable backend ([5a3a9f6](https://github.com/yohimik/kit/commit/5a3a9f6afd2b1be9f0ca199f191737decbc1b416))
  Add JSON and text output, custom formatting and transforms, typed
  fields and context loggers. Cover output failures and concurrent use.

### Fixes

- write the zero timestamp in text events ([281e231](https://github.com/yohimik/kit/commit/281e231bb38d55ad019a8bc6fd024f0523dfce32))
  The text handler dropped the time key when the clock returned the zero
  time, as an unset mock clock does. JSON events already kept it.

- use the root logger when a context has no logger ([c663261](https://github.com/yohimik/kit/commit/c663261ba186574e5af5539fce58e0bb77edc383))
  Return the same default logger for nil and unannotated contexts.
  Preserve explicit overrides, including disabled logging, and keep
  LookupLogger limited to attached loggers.

### Dependencies

- [clock](https://github.com/yohimik/kit/releases/tag/pkg/clock/v1.0.0-rc.0): 0.0.0 -> 1.0.0-rc.0
