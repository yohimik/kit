package pflagbind

import (
	"slices"
	"testing"

	"github.com/spf13/pflag"
)

var bindings = Bindings{
	"concurrency": "concurrency", "logLevel": "log-level", "logFormat": "log-format",
	"app.quiet": "quiet", "tags": "tag", "missing": "unknown",
}

func newFlags() *pflag.FlagSet {
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	fs.IntSlice("concurrency", []int{1}, "")
	fs.String("log-level", "info", "")
	fs.String("log-format", "text", "")
	fs.Bool("quiet", true, "")
	fs.StringArray("tag", nil, "")
	fs.Int("other", 0, "")
	return fs
}

func TestOnlyChanged(t *testing.T) {
	fs := newFlags()
	bound := bindings.Bind(BoundOptions{Dependencies: BoundDependencies{FlagSet: fs}})
	if bindings.Overrides(nil) != nil || bindings.Bind(BoundOptions{}).Overrides() != nil || bindings.Overrides(fs) != nil || bound.Overrides() != nil {
		t.Fatal("defaults produced overrides")
	}
	if err := fs.Parse([]string{"--other=1"}); err != nil {
		t.Fatal(err)
	}
	if bindings.Overrides(fs) != nil || bound.Overrides() != nil {
		t.Fatal("unbound flag produced overrides")
	}
	if err := fs.Parse([]string{"--quiet=false", "--log-level=info", "--log-format=", "--concurrency=4,2", "--tag=a,b", "--tag=c"}); err != nil {
		t.Fatal(err)
	}
	for _, got := range []map[string]any{bindings.Overrides(fs), bound.Overrides()} {
		if len(got) != 5 || got["logLevel"] != "info" || got["logFormat"] != "" || got["app.quiet"] != "false" || !slices.Equal(got["concurrency"].([]string), []string{"4", "2"}) || !slices.Equal(got["tags"].([]string), []string{"a,b", "c"}) {
			t.Fatalf("overrides: %#v", got)
		}
	}
}

func BenchmarkOverrides(b *testing.B) {
	for name, args := range map[string][]string{"defaults": nil, "scalar": {"--log-level=debug"}, "mixed": {"--log-level=debug", "--log-format=json", "--concurrency=4,2"}} {
		fs := newFlags()
		if err := fs.Parse(args); err != nil {
			b.Fatal(err)
		}
		bound := bindings.Bind(BoundOptions{Dependencies: BoundDependencies{FlagSet: fs}})
		b.Run(name+"/lookup", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				bindings.Overrides(fs)
			}
		})
		b.Run(name+"/bound", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				bound.Overrides()
			}
		})
	}
}

func TestEndToEndRebindAfterRegistration(t *testing.T) {
	fs := pflag.NewFlagSet("backend", pflag.ContinueOnError)
	names := Bindings{"backend.port": "port", "backend.tags": "tags"}
	old := names.Bind(BoundOptions{Dependencies: BoundDependencies{FlagSet: fs}})
	fs.Int("port", 80, "")
	fs.StringSlice("tags", []string{"default"}, "")
	bound := names.Bind(BoundOptions{Dependencies: BoundDependencies{FlagSet: fs}})
	if names.Bind(BoundOptions{}).Overrides() != nil || names.Overrides(nil) != nil || bound.Overrides() != nil || names.Overrides(fs) != nil {
		t.Fatal("unparsed defaults leaked into overrides")
	}
	if err := fs.Parse([]string{"--port=0", "--tags="}); err != nil {
		t.Fatal(err)
	}
	if old.Overrides() != nil {
		t.Fatal("existing binding changed when flags were added")
	}
	for _, got := range []map[string]any{bound.Overrides(), names.Overrides(fs)} {
		tags, ok := got["backend.tags"].([]string)
		if !ok || len(tags) != 0 || got["backend.port"] != "0" {
			t.Fatalf("explicit resets lost: %#v", got)
		}
	}
}
