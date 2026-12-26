package flags_test

import (
	"slices"
	"strings"
	"sync"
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
	var bindings pflagbind.Boundx = mappings.Bind(pflagbind.BoundOptions{Dependencies: pflagbind.BoundDependencies{FlagSet: build}})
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

func TestEndToEndConcurrentParseIsolation(t *testing.T) {
	set := flags.Set{"include": {Kind: flags.List}, "verbose": {Kind: flags.Bool}, "limit": {Kind: flags.Int}}
	args := []string{"--include=old", "--include=", "--include=a,b", "--include", "c", "--verbose=false", "--limit", "-1", "--", "--verbose"}
	var readers sync.WaitGroup
	for range 32 {
		readers.Go(func() {
			values, rest, err := set.Parse(args)
			items, ok := values["include"].([]string)
			if err != nil || !ok || !slices.Equal(items, []string{"a", "b", "c"}) || values["verbose"] != false || values["limit"] != -1 || !slices.Equal(rest, []string{"--verbose"}) {
				t.Errorf("parse returned %v, %q, %v", values, rest, err)
				return
			}
			items[0] = "changed"
			delete(values, "verbose")
		})
	}
	readers.Wait()
}

func TestEndToEndRejectedArgumentsAndRetry(t *testing.T) {
	var parser flags.Setx = flags.Set{"target": {}, "jobs": {Kind: flags.Int}, "force": {Kind: flags.Bool}}
	for _, bad := range []string{"-f", "--token=private", "--jobs=private", "--force=private", "--target"} {
		args := []string{"--target=old", "--force", bad, "--", "deploy"}
		values, rest, err := parser.Parse(args)
		if err == nil || values != nil || rest != nil || strings.Contains(err.Error(), "private") {
			t.Fatalf("rejected invocation returned %v, %q, %v", values, rest, err)
		}
		args[2] = "--jobs=0"
		values, rest, err = parser.Parse(args)
		if err != nil || len(values) != 3 || values["jobs"] != 0 || values["target"] != "old" || values["force"] != true || !slices.Equal(rest, []string{"deploy"}) {
			t.Fatalf("corrected invocation returned %v, %q, %v", values, rest, err)
		}
	}
}

func TestEndToEndOptions(t *testing.T) {
	definitions := flags.Set{"debug": {Kind: flags.Bool}}
	set := flags.NewSet(flags.Options{OverrideSettings: flags.Settings{Flags: definitions}})
	delete(definitions, "debug")
	values, _, err := set.Parse([]string{"--debug=false"})
	if err != nil || values["debug"] != false {
		t.Fatalf("definition snapshot: %v, %v", values, err)
	}

	names := pflagbind.Bindings{"logging.debug": "debug"}
	bindings := pflagbind.NewBindings(pflagbind.Options{OverrideSettings: pflagbind.Settings{Names: names}})
	delete(names, "logging.debug")
	fs := pflag.NewFlagSet("example", pflag.ContinueOnError)
	fs.Bool("debug", true, "")
	bound := bindings.Bind(pflagbind.BoundOptions{Dependencies: pflagbind.BoundDependencies{FlagSet: fs}})
	if err := fs.Parse([]string{"--debug=false"}); err != nil {
		t.Fatal(err)
	}
	if got := bound.Overrides(); got["logging.debug"] != "false" {
		t.Fatalf("binding snapshot: %v", got)
	}
}
