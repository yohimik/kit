//go:build !race

package logger_test

import (
	"io"
	"testing"
	"time"

	"github.com/yohimik/kit/pkg/logger"
)

const allocationRunCount = 1000

func TestLogAllocations(t *testing.T) {
	log := newLogger(t, logger.Options{Dependencies: logger.Dependencies{Output: io.Discard}}).With(logger.Str("service", "api"))
	fields := []logger.Field{logger.Int("id", 1)}
	if got := testing.AllocsPerRun(allocationRunCount, func() { log.Debug("ignored", fields...) }); got != 0 {
		t.Errorf("disabled event allocated %.2f times", got)
	}
	if got := testing.AllocsPerRun(allocationRunCount, func() { log.Info("started") }); got != 0 {
		t.Errorf("child event allocated %.2f times", got)
	}
	precise := newLogger(t, logger.Options{
		OverrideSettings: logger.Settings{TimeFormat: time.RFC3339Nano},
		Dependencies:     logger.Dependencies{Output: io.Discard},
	})
	if got := testing.AllocsPerRun(allocationRunCount, func() { precise.Info("started") }); got != 0 {
		t.Errorf("event with a time layout allocated %.2f times", got)
	}
}
