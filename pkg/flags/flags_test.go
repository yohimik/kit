package flags

import (
	"slices"
	"strings"
	"testing"
)

var options = Set{
	"log-level": {Key: "logLevel"},
	"quiet":     {Kind: Bool},
	"count":     {Kind: Int},
	"jobs":      {Key: "build.concurrency", Kind: List},
}

func TestParse(t *testing.T) {
	args := []string{
		"--quiet", "--log-level=debug", "--jobs", "4,2", "--jobs=1",
		"--count", "-3", "--quiet=false", "--log-level=", "--", "--unknown",
	}
	got, rest, err := options.Parse(args)
	if err != nil || len(got) != 4 || got["quiet"] != false || got["logLevel"] != "" ||
		got["count"] != -3 || !slices.Equal(rest, []string{"--unknown"}) {
		t.Fatalf("Parse: %#v %q %v", got, rest, err)
	}
	if !slices.Equal(got["build.concurrency"].([]string), []string{"4", "2", "1"}) {
		t.Fatal(got)
	}
}

func TestEmptyListClearsPreviousValues(t *testing.T) {
	got, rest, err := options.Parse([]string{"--quiet", "--jobs=4,2", "--jobs=", "run", "--count=2"})
	if err != nil || got["quiet"] != true || len(got) != 2 ||
		len(got["build.concurrency"].([]string)) != 0 || !slices.Equal(rest, []string{"run", "--count=2"}) {
		t.Fatalf("Parse: %#v %q %v", got, rest, err)
	}
}

func TestInlineValuesPreserveEqualsAndZero(t *testing.T) {
	got, _, err := options.Parse([]string{"--log-level=a=b", "--count=0"})
	if err != nil || got["logLevel"] != "a=b" || got["count"] != 0 {
		t.Fatalf("Parse: %#v %v", got, err)
	}
}

func TestNoOverrides(t *testing.T) {
	for _, args := range [][]string{nil, {"-"}, {"subcommand", "--quiet"}, {"--", "--quiet"}} {
		got, rest, err := options.Parse(args)
		if len(args) > 0 && args[0] == "--" {
			args = args[1:]
		}
		if err != nil || got != nil || !slices.Equal(rest, args) {
			t.Fatalf("Parse: %#v %q %v", got, rest, err)
		}
	}
}

func TestInvalidInputIsAtomic(t *testing.T) {
	for _, arg := range []string{"--unknown", "--=v", "-q", "--quiet=maybe", "--count=2.5", "--count", "--log-level", "--jobs"} {
		got, _, err := options.Parse([]string{"--quiet", arg, "--quiet"})
		if err == nil || got != nil {
			t.Errorf("%s: %#v %v", arg, got, err)
		}
	}
	if _, _, err := options.Parse([]string{"--count"}); err == nil {
		t.Error("missing final argument")
	}
}

func BenchmarkParse(b *testing.B) {
	for name, args := range map[string][]string{
		"empty":  nil,
		"scalar": {"--log-level=debug"},
		"mixed":  {"--jobs", "4,2", "--quiet=false", "--count=4", "--log-level=debug"},
	} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, _, err := options.Parse(args); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestInvalidOptionsOmitValues(t *testing.T) {
	const secret = "private-value"
	for _, prefix := range []string{"-token=", "--unknown=", "--count=", "--quiet="} {
		_, _, err := options.Parse([]string{prefix + secret})
		if err == nil || strings.Contains(err.Error(), secret) {
			t.Errorf("%s must fail without disclosing its value", prefix)
		}
	}
}
