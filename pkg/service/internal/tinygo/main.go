// Command tinygo exercises the package in a program TinyGo can build.
// The TinyGo gate runs it because TinyGo cannot compile the test suite.
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"

	"github.com/yohimik/kit/pkg/config"
	"github.com/yohimik/kit/pkg/graceful"
	"github.com/yohimik/kit/pkg/logger"
	"github.com/yohimik/kit/pkg/service"
)

func run() error {
	signals := make(chan os.Signal, 1)
	shutdown := graceful.NewSubscription(context.Background(), graceful.Options{Dependencies: graceful.Dependencies{Signals: signals}})
	defer shutdown.Close()
	var out bytes.Buffer
	worker := service.New(service.Options{
		OverrideSettings: service.Settings{Name: "startup"},
		Dependencies: service.Dependencies{
			Tree: &config.Tree{Root: map[string]any{
				"name":   "worker",
				"logger": map[string]any{"level": "debug", "fieldsFirst": true, "omitStack": true},
				"server": map[string]any{"port": 8080},
			}},
			Graceful: shutdown,
			Log:      logger.Dependencies{Output: &out},
		},
	})
	defer worker.Stop()
	if err := worker.Load(); err != nil {
		return err
	}
	worker.Logger().Debug("ready", logger.Int("port", worker.Settings()["server"].(map[string]any)["port"].(int)))
	if worker.Name() != "worker" || !strings.HasPrefix(out.String(), `{"level":"debug","service":"worker","port":8080,"time":`) {
		return fmt.Errorf("service: name %q, output %q", worker.Name(), out.String())
	}
	signals <- syscall.SIGTERM
	<-worker.Context().Done()
	worker.Stop()
	if !errors.Is(worker.Context().Err(), context.Canceled) || worker.FlushError() != nil {
		return fmt.Errorf("service: stopped with %v, flush %v", worker.Context().Err(), worker.FlushError())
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
