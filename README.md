# kit

kit is a collection of Go libraries for building command-line tools, backend services and other applications.
The configuration decoder and native flag parser avoid reflection to keep Kit friendly to TinyGo.

In our benchmarks, kit was **the fastest of the libraries tested** for both
[loading JSON into a Go struct](pkg/config/benchmarks) and
[turning command-line flags into configuration overrides](pkg/flags/benchmarks).

| Package              | Purpose                                                                                                                                                            |
|----------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| [config](pkg/config) | Load JSON, YAML and TOML, combine files with `$ref`, and decode settings into Go structs. Reload configuration when a file or one of its referenced files changes. |
| [flags](pkg/flags)   | Parse command-line options into configuration overrides. Turn explicitly set pflag or Cobra flags into overrides while preserving list values.                     |

## License

kit is licensed under the [MIT License](LICENSE).
