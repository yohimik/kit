package benchmarks

import (
	"flag"
	"slices"
	"testing"

	"github.com/spf13/pflag"

	"github.com/yohimik/kit/pkg/config"
	"github.com/yohimik/kit/pkg/flags"
	"github.com/yohimik/kit/pkg/flags/pflagbind"
)

const (
	applicationName   = "app"
	defaultPort       = 80
	defaultLogLevel   = "info"
	defaultDebugValue = true
	emptyHelp         = ""
	defaultName       = ""
)

func parseKit(args []string) (map[string]any, error) {
	set := flags.Set{
		"log-level": {Key: "logLevel"},
		"port":      {Kind: flags.Int},
		"debug":     {Kind: flags.Bool},
		"name":      {},
	}
	out, _, err := set.Parse(args)
	return out, err
}

func parseStd(args []string) (map[string]any, error) {
	fs := flag.NewFlagSet(applicationName, flag.ContinueOnError)
	fs.String("log-level", defaultLogLevel, emptyHelp)
	fs.Int("port", defaultPort, emptyHelp)
	fs.Bool("debug", defaultDebugValue, emptyHelp)
	fs.String("name", defaultName, emptyHelp)
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	var out map[string]any
	fs.Visit(func(f *flag.Flag) {
		if out == nil {
			out = make(map[string]any)
		}
		key := f.Name
		if key == "log-level" {
			key = "logLevel"
		}
		out[key] = f.Value.(flag.Getter).Get()
	})
	return out, nil
}

func parsePflag(args []string) (map[string]any, error) {
	fs := pflag.NewFlagSet(applicationName, pflag.ContinueOnError)
	fs.String("log-level", defaultLogLevel, emptyHelp)
	fs.Int("port", defaultPort, emptyHelp)
	fs.Bool("debug", defaultDebugValue, emptyHelp)
	fs.String("name", defaultName, emptyHelp)
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	bindings := pflagbind.Bindings{
		"logLevel": "log-level",
		"port":     "port",
		"debug":    "debug",
		"name":     "name",
	}
	return bindings.Overrides(fs), nil
}

var parsers = map[string]func([]string) (map[string]any, error){"Kit": parseKit, "flag": parseStd, "pflag": parsePflag}
var args = []string{"--log-level=debug", "--port=8080", "--debug=false"}

func TestEndToEndSameOverrides(t *testing.T) {
	for name, parse := range parsers {
		ov, err := parse(args)
		if err != nil {
			t.Fatal(name, err)
		}
		tree := config.Tree{Root: map[string]any{"LOGLEVEL": "error", "name": "web", "debug": true, "port": 1234}}
		cfg := tree.Settings(nil, config.MergeOverrides(config.Overrides{"logLevel": "warn"}, ov))
		var level, appName string
		var isDebug bool
		var port int
		err = config.DecodeObject(cfg, "", config.Fields{
			"loglevel": config.String(&level),
			"port":     config.Int(&port),
			"debug":    config.Bool(&isDebug),
			"name":     config.String(&appName),
		})
		if err != nil || level != "debug" || isDebug || port != 8080 || appName != "web" || len(ov) != 3 {
			t.Errorf("%s: %#v %v", name, cfg, err)
		}
	}
}

func BenchmarkArgsToOverrides(b *testing.B) {
	for name, parse := range parsers {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := parse(args); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestEndToEndExplicitFlagsOverrideEnvironment(t *testing.T) {
	input := []string{"--concurrency", "4,2", "--log-level=debug"}
	fs := pflag.NewFlagSet("cli", pflag.ContinueOnError)
	fs.IntSlice("concurrency", nil, "")
	fs.String("log-level", defaultLogLevel, emptyHelp)
	fs.String("log-format", "text", "")
	if err := fs.Parse(input); err != nil {
		t.Fatal(err)
	}
	bindings := pflagbind.Bindings{"concurrency": "concurrency", "logLevel": "log-level", "logging.format": "log-format"}
	set := flags.Set{"concurrency": {Kind: flags.List}, "log-level": {Key: "logLevel"}, "log-format": {Key: "logging.format"}}
	native, _, err := set.Parse(input)
	if err != nil {
		t.Fatal(err)
	}
	env, err := (config.EnvBinding{
		OverrideSettings: config.EnvBindingSettings{Prefix: "APP_", Keys: []string{"logLevel", "logging.format"}},
		Dependencies:     config.EnvBindingDependencies{Environ: []string{"APP_LOGLEVEL=warn", "APP_LOGGING_FORMAT=json"}},
	}).Overrides(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	tree := config.Tree{Root: map[string]any{"LOGLEVEL": "error", "Logging": map[string]any{"format": "file"}, "concurrency": 1}}
	for _, ov := range []config.Overrides{native, bindings.Overrides(fs), bindings.Bind(pflagbind.BoundOptions{Dependencies: pflagbind.BoundDependencies{FlagSet: fs}}).Overrides()} {
		var jobs []int
		var level, format string
		settings := tree.Settings(nil, config.MergeOverrides(env, ov))
		err := config.DecodeObject(settings, "", config.Fields{
			"loglevel": config.String(&level),
			"logging": func(v any, at string) error {
				return config.DecodeObject(v, at, config.Fields{"format": config.String(&format)})
			},
			"concurrency": config.Ints(&jobs),
		})
		if err != nil || level != "debug" || format != "json" || !slices.Equal(jobs, []int{4, 2}) {
			t.Fatalf("settings: %#v %v", settings, err)
		}
	}
}
