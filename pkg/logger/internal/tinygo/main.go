// Command tinygo exercises the package in a program TinyGo can build.
// The TinyGo gate runs it because TinyGo cannot compile the test suite.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/yohimik/kit/pkg/clock"
	"github.com/yohimik/kit/pkg/logger"
)

func run() error {
	stamp := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	var lines []string
	for _, settings := range []logger.Settings{
		{AreFieldsFirst: true, Level: logger.LevelDebug},
		{Format: logger.FormatText},
		{Format: logger.FormatPretty, IsColorOmitted: true},
	} {
		var out bytes.Buffer
		log, err := logger.New(logger.Options{
			OverrideSettings: settings,
			Dependencies:     logger.Dependencies{Output: &out, Clock: clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: stamp}})},
		})
		if err != nil {
			return err
		}
		child := log.With(logger.Str("worker", "api"))
		child.Trace("hidden", logger.Lazy("dump", func() any { panic("built for a disabled level") }))
		child.Info("done", logger.Int("tries", 2), logger.Err(nil), logger.Strs("tags", []string{"a"}), logger.Hex("id", []byte{0xbe, 0xef}))
		child.Debug("poll", logger.Any("bytes", []byte("AB")), logger.Lazy("id", func() any { return 7 }))
		child.Error("failed", logger.Err(errors.New("refused")), logger.Lazy("dump", func() any { return "state" }))
		if err := log.Flush(); err != nil {
			return err
		}
		lines = append(lines, out.String())
	}
	want := `{"level":"info","worker":"api","tries":2,"tags":["a"],"id":"beef","time":"2026-01-02T03:04:05Z","message":"done"}` + "\n"
	want += `{"level":"debug","worker":"api","bytes":"AB","id":7,"time":"2026-01-02T03:04:05Z","message":"poll"}` + "\n"
	if !strings.HasPrefix(lines[0], want) {
		return fmt.Errorf("logger: JSON wrote %q", lines[0])
	}
	for _, output := range lines {
		// TinyGo reports no frames. The trace must then be absent, never a blank frame.
		if strings.Contains(output, "hidden") || strings.Contains(output, " .:0") || strings.Count(output, "refused") != 1 ||
			strings.Count(output, "state") != 1 || strings.Contains(output, "<nil>") || strings.Contains(output, "null") {
			return fmt.Errorf("logger: wrote %q", output)
		}
	}
	if !strings.Contains(lines[1], "level=info message=done worker=api tries=2") || !strings.Contains(lines[2], "INF done") {
		return fmt.Errorf("logger: text %q, pretty %q", lines[1], lines[2])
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
