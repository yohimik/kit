// Command tinygo exercises the package in a program TinyGo can build.
// The TinyGo gate runs it because TinyGo cannot compile the test suite.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/yohimik/kit/pkg/config"
)

type server struct {
	port  int
	hosts []string
}

type limits struct{ burst int }

func run() error {
	dir, err := os.MkdirTemp("", "kit-config")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	files := map[string]string{
		"app.json":    `{"name":"api","server":{"$ref":"server.yaml"},"limits":{"$ref":"limits.toml"}}`,
		"server.yaml": "port: 8080\nhosts: [a, b]\n",
		"limits.toml": "burst = 4\n",
		"gated.json":  `{"$ref":{"if":"true","then":"server.yaml"}}`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			return err
		}
	}
	loader := config.NewLoader(config.Options{
		OverrideSettings: config.Settings{Path: filepath.Join(dir, "app.json"), Flags: config.Overrides{"server.port": 9000}},
	})
	tree, err := loader.LoadSettings(context.Background())
	if err != nil {
		return err
	}
	var name string
	var listener *server
	var limit *limits
	err = config.DecodeObject(tree.Root, "", config.Fields{
		"name": config.String(&name),
		"server": config.Object(&listener, func(dst *server) config.Fields {
			return config.Fields{"port": config.Int(&dst.port), "hosts": config.Strings(&dst.hosts)}
		}),
		"limits": config.Object(&limit, func(dst *limits) config.Fields {
			return config.Fields{"burst": config.Int(&dst.burst)}
		}),
	})
	if err != nil || name != "api" || listener.port != 9000 || limit.burst != 4 || len(listener.hosts) != 2 || len(tree.Files) != 3 {
		return fmt.Errorf("config: decoded %q %+v %+v from %v: %v", name, listener, limit, tree.Files, err)
	}
	_, err = loader.ReadTree(context.Background(), filepath.Join(dir, "gated.json"))
	if !errors.Is(err, config.ErrConditionsOff) {
		return fmt.Errorf("config: a condition without an evaluator returned %v", err)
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
