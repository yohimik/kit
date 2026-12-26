# Changelog

## pkg/flags/v1.0.0-rc.1 (2026-12-26)

### Features

- take flag definitions, names and the flag set in options halves ([3d31b2b](https://github.com/yohimik/kit/commit/3d31b2b51e75f962097ed845554f155e48893873))
  flags.Options and pflagbind.Options hold Settings in OverrideSettings, and
  BoundOptions holds the flag set in Dependencies.


## pkg/flags/v1.0.0-rc.0 (2026-12-24)

### Breaking Changes

- snapshot flag definitions and binding options ([50b1cf0](https://github.com/yohimik/kit/commit/50b1cf01318b00cf9e0bfae92854003fa9bb5eac))

### Features

- parse arguments with a pflag set through Setx ([de08aed](https://github.com/yohimik/kit/commit/de08aedd09b690dedafc62474ebb446808ba2cfc))
  Add pflagbind.Parser so a pflag set can serve as a flags.Setx.

- expose parser and flag binding interfaces ([8e45486](https://github.com/yohimik/kit/commit/8e4548633e839a1e4853d61c2d82b4ebd9677689))
  Allow consumers to inject option parsers and bound flag readers.

- move library ([f3bcc11](https://github.com/yohimik/kit/commit/f3bcc1109d502c454749c10a52eb94d896eef942))

### Fixes

- report invalid option kinds before consuming values ([a57965c](https://github.com/yohimik/kit/commit/a57965cd6c93a4fb4c405ef92c546c639c1f8c37))
