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
	bound := bindings.Bind(fs)
	if bindings.Overrides(nil) != nil || bindings.Bind(nil).Overrides() != nil || bindings.Overrides(fs) != nil || bound.Overrides() != nil {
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
		bound := bindings.Bind(fs)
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
