package flags_test

import (
	"slices"
	"testing"

	"github.com/spf13/pflag"

	"github.com/yohimik/kit/pkg/flags"
	"github.com/yohimik/kit/pkg/flags/pflagbind"
)

func TestEndToEndSubcommandOverrides(t *testing.T) {
	args := []string{"--log-level=debug", "build", "--jobs=4,2", "--cache=false", "app"}
	var global flags.Setx = flags.Set{"log-level": {Key: "logLevel"}}
	overrides, rest, err := global.Parse(args)
	if err != nil {
		t.Fatal(err)
	}
	if overrides["logLevel"] != "debug" || len(rest) == 0 || rest[0] != "build" {
		t.Fatalf("unexpected global overrides %v or subcommand %q", overrides, rest)
	}

	build := pflag.NewFlagSet("build", pflag.ContinueOnError)
	build.IntSlice("jobs", nil, "")
	build.Bool("cache", true, "")
	build.String("target", "local", "")
	var mappings pflagbind.Bindingsx = pflagbind.Bindings{
		"build.jobs":   "jobs",
		"build.cache":  "cache",
		"build.target": "target",
	}
	var bindings pflagbind.Boundx = mappings.Bind(build)
	if err := build.Parse(rest[1:]); err != nil {
		t.Fatal(err)
	}

	values := bindings.Overrides()
	jobs, ok := values["build.jobs"].([]string)
	if !ok || !slices.Equal(jobs, []string{"4", "2"}) || values["build.cache"] != "false" {
		t.Fatalf("unexpected build overrides %v", values)
	}
	if _, ok := values["build.target"]; ok {
		t.Fatal("omitted target produced an override")
	}
	if !slices.Equal(build.Args(), []string{"app"}) {
		t.Fatalf("unexpected build arguments %q", build.Args())
	}
}

func TestEndToEndInvalidKind(t *testing.T) {
	set := flags.Set{"debug": {Kind: flags.Bool}, "limit": {Kind: flags.Kind(255)}}
	for _, arg := range []string{"--limit", "--limit=private"} {
		overrides, rest, err := set.Parse([]string{"--debug", arg})
		if overrides != nil || rest != nil || err == nil || err.Error() != "flags: invalid kind for --limit" {
			t.Fatalf("invalid kind returned %v, %v, %v", overrides, rest, err)
		}
	}
}
