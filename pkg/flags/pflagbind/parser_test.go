package pflagbind_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/spf13/pflag"
	"github.com/yohimik/kit/pkg/flags"
	"github.com/yohimik/kit/pkg/flags/pflagbind"
)

func TestEndToEndParserAsFlagSet(t *testing.T) {
	flagSet := pflag.NewFlagSet("test", pflag.ContinueOnError)
	flagSet.SetOutput(new(discard))
	names := pflagbind.Bindings{"logLevel": "log-level", "tags": "tag", "missing": "unknown"}
	var parser flags.Setx = pflagbind.NewParser(pflagbind.ParserOptions{
		OverrideSettings: pflagbind.ParserSettings{Names: names},
		Dependencies:     pflagbind.ParserDependencies{FlagSet: flagSet},
	})
	names["logLevel"] = "replaced"
	flagSet.StringP("log-level", "l", "info", "")
	flagSet.StringArray("tag", nil, "")
	flagSet.Bool("dry-run", false, "")

	overrides, rest, err := parser.Parse([]string{"run", "one"})
	if err != nil || overrides != nil || !slices.Equal(rest, []string{"run", "one"}) {
		t.Fatalf("defaults returned %v, %v, %v", overrides, rest, err)
	}
	overrides, rest, err = parser.Parse([]string{"-l", "debug", "--tag=a", "--dry-run", "run", "--tag", "b", "--", "--raw"})
	if err != nil || len(overrides) != 2 || overrides["logLevel"] != "debug" ||
		!slices.Equal(overrides["tags"].([]string), []string{"a", "b"}) || !slices.Equal(rest, []string{"run", "--raw"}) {
		t.Fatalf("parse returned %v, %v, %v", overrides, rest, err)
	}
	if overrides, rest, err := parser.Parse([]string{"--unknown"}); err == nil || overrides != nil || rest != nil {
		t.Fatalf("unknown flag returned %v, %v, %v", overrides, rest, err)
	}
	if _, _, err := parser.Parse([]string{"--help"}); !errors.Is(err, pflag.ErrHelp) {
		t.Fatalf("help returned %v", err)
	}
	args := []string{"--log-level=warn"}
	overrides, rest, err = pflagbind.NewParser(pflagbind.ParserOptions{}).Parse(args)
	if err != nil || overrides != nil || !slices.Equal(rest, args) {
		t.Fatalf("a parser without a flag set returned %v, %v, %v", overrides, rest, err)
	}
}

type discard struct{}

func (*discard) Write(text []byte) (int, error) { return len(text), nil }
