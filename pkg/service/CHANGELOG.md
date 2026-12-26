# Changelog

## pkg/service/v1.0.0-rc.3 (2026-12-26)

### Fixes

- read fold collisions through the config error methods ([11da719](https://github.com/yohimik/kit/commit/11da719e6af3cfff44cc5194870cfff971ebaaf9))

### Dependencies

- [clock](https://github.com/yohimik/kit/releases/tag/pkg/clock/v1.0.0-rc.2): 1.0.0-rc.1 -> 1.0.0-rc.2
- [config](https://github.com/yohimik/kit/releases/tag/pkg/config/v1.0.0-rc.2): 1.0.0-rc.1 -> 1.0.0-rc.2
- [flags](https://github.com/yohimik/kit/releases/tag/pkg/flags/v1.0.0-rc.1): 1.0.0-rc.0 -> 1.0.0-rc.1
- [graceful](https://github.com/yohimik/kit/releases/tag/pkg/graceful/v1.0.0-rc.2): 1.0.0-rc.1 -> 1.0.0-rc.2


## pkg/service/v1.0.0-rc.2 (2026-12-25)

### Features

- pass typed fields through the config logger and read omitEmptyMessage ([ca01755](https://github.com/yohimik/kit/commit/ca017554fd26e49281b76d14b15e102382909653))
  NewConfigLogger maps each configuration field to its typed logger field
  and accepts IsStackOmitted. The logger section reads omitEmptyMessage.

### Dependencies

- [clock](https://github.com/yohimik/kit/releases/tag/pkg/clock/v1.0.0-rc.1): 1.0.0-rc.0 -> 1.0.0-rc.1
- [config](https://github.com/yohimik/kit/releases/tag/pkg/config/v1.0.0-rc.1): 1.0.0-rc.0 -> 1.0.0-rc.1
- [graceful](https://github.com/yohimik/kit/releases/tag/pkg/graceful/v1.0.0-rc.1): 1.0.0-rc.0 -> 1.0.0-rc.1
- [logger](https://github.com/yohimik/kit/releases/tag/pkg/logger/v1.0.0-rc.2): 1.0.0-rc.1 -> 1.0.0-rc.2


## pkg/service/v1.0.0-rc.1 (2026-12-24)

### Features

- read logger.fieldsFirst in service settings ([e77588b](https://github.com/yohimik/kit/commit/e77588b884a3180a059183e5214db219038aae01))

### Dependencies

- [logger](https://github.com/yohimik/kit/releases/tag/pkg/logger/v1.0.0-rc.1): 1.0.0-rc.0 -> 1.0.0-rc.1
- [pubsub](https://github.com/yohimik/kit/releases/tag/pkg/pubsub/v1.0.0-rc.1): 1.0.0-rc.0 -> 1.0.0-rc.1


## pkg/service/v1.0.0-rc.0 (2026-12-24)

### Breaking Changes

- reuse logger dependencies during startup ([623cac1](https://github.com/yohimik/kit/commit/623cac14b726d5d00e72811610655380414bc5c2))
  Inherit the service clock unless the logger supplies its own. Keep
  configuration keys and source precedence unchanged. Document the
  constructor convention for contributors.

- share one clock with the logger and loader ([0490de6](https://github.com/yohimik/kit/commit/0490de644a0ca56ba363b7ed7d7775069fb5570a))
  Pass the service clock to the default loader and to all loggers
  created during startup. Preserve caller-owned implementations.

- resolve the service name and logger during load ([51fd41e](https://github.com/yohimik/kit/commit/51fd41e4bffa04e483cbc92f22c343092db80962))
  Decode service settings with the generated field table and publish
  the resolved name and child logger together through the context.
  Keep the logger.omitStack key and honor explicit false values.

  Use Options.OverrideSettings for the initial name and logger settings.
  Pass implementations through Options.Dependencies and configure the
  path, environment and flags on the config loader.

- load layered settings and flush logs on shutdown ([0f99601](https://github.com/yohimik/kit/commit/0f996013fbd8a77f6d5d9e694977b644415ad6a0))
  Load file, environment and flag settings before creating the named
  logger. Report startup failures safely and join pending shutdown
  flushes. Expose Load and Stop through Servicex.

### Features

- accept resolved settings and a boot logger in a service ([a62192f](https://github.com/yohimik/kit/commit/a62192f6d061abd738b1fb5f02eee675f65eb95d))
  Skip the service field for a service without a name.
  Add Dependencies.Tree for a configuration the application resolved,
  Dependencies.Resolver to map its own keys to the service settings and
  Dependencies.BootLogger to log until Load installs the configured
  logger. Export the config logger adapter as NewConfigLogger.

- read the pretty format, time layout and color settings ([7be4c2a](https://github.com/yohimik/kit/commit/7be4c2a8693e3f1b0f6dfe236e2f6a10bd635921))
  Accept logger.format pretty, logger.timeFormat and logger.omitColor.

- configure fatal logging and error traces ([62b3f0c](https://github.com/yohimik/kit/commit/62b3f0c05d48452786a1d73c48032537c486918e))
  Accept the fatal threshold and the omitStack setting through Load.
  Verify that shutdown flushes fatal events with the service name.

- share a named lifetime and dependencies across workers ([5a3a9f6](https://github.com/yohimik/kit/commit/5a3a9f6afd2b1be9f0ca199f191737decbc1b416))
  Embed a service with a child logger, clock, config loader, flag parser
  and event pool. Cancel on soft shutdown without closing a shared
  listener. Exercise cancellation, logging and settings end to end.

### Fixes

- name the key in invalid logger level errors ([ecea055](https://github.com/yohimik/kit/commit/ecea0559dde192af4a74e132d8a3bbcf0042c3aa))
  Report an unsupported logger.level with its key path, as the other logger
  settings do, without echoing the rejected value.

### Dependencies

- [clock](https://github.com/yohimik/kit/releases/tag/pkg/clock/v1.0.0-rc.0): 0.0.0 -> 1.0.0-rc.0
- [config](https://github.com/yohimik/kit/releases/tag/pkg/config/v1.0.0-rc.0): 0.0.0 -> 1.0.0-rc.0
- [flags](https://github.com/yohimik/kit/releases/tag/pkg/flags/v1.0.0-rc.0): 0.0.0 -> 1.0.0-rc.0
- [graceful](https://github.com/yohimik/kit/releases/tag/pkg/graceful/v1.0.0-rc.0): 0.0.0 -> 1.0.0-rc.0
- [logger](https://github.com/yohimik/kit/releases/tag/pkg/logger/v1.0.0-rc.0): 0.0.0 -> 1.0.0-rc.0
- [pubsub](https://github.com/yohimik/kit/releases/tag/pkg/pubsub/v1.0.0-rc.0): 0.0.0 -> 1.0.0-rc.0
