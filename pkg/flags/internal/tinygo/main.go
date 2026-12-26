// Command tinygo exercises the package in a program TinyGo can build.
// The TinyGo gate runs it because TinyGo cannot compile the test suite.
package main

import (
	"fmt"
	"os"

	"github.com/spf13/pflag"
	"github.com/yohimik/kit/pkg/flags"
	"github.com/yohimik/kit/pkg/flags/pflagbind"
)

func run() error {
	var native flags.Setx = flags.NewSet(flags.Options{OverrideSettings: flags.Settings{Flags: flags.Set{
		"port": {Kind: flags.Int}, "tag": {Kind: flags.List, Key: "tags"}, "dry-run": {Kind: flags.Bool},
	}}})
	overrides, rest, err := native.Parse([]string{"--port=0", "--tag", "a,b", "--dry-run", "run"})
	if err != nil || overrides["port"] != 0 || len(overrides["tags"].([]string)) != 2 || overrides["dry-run"] != true || len(rest) != 1 {
		return fmt.Errorf("flags: parsed %v, %v: %v", overrides, rest, err)
	}
	flagSet := pflag.NewFlagSet("smoke", pflag.ContinueOnError)
	flagSet.String("log-level", "info", "")
	var adapter flags.Setx = pflagbind.NewParser(pflagbind.ParserOptions{
		OverrideSettings: pflagbind.ParserSettings{Names: pflagbind.Bindings{"logLevel": "log-level"}},
		Dependencies:     pflagbind.ParserDependencies{FlagSet: flagSet},
	})
	overrides, rest, err = adapter.Parse([]string{"--log-level", "debug", "run"})
	if err != nil || overrides["logLevel"] != "debug" || len(rest) != 1 {
		return fmt.Errorf("flags: pflag parsed %v, %v: %v", overrides, rest, err)
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("ok")
}
