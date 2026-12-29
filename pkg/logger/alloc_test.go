//go:build !race

package logger_test

import (
	"io"
	"testing"
	"time"

	"github.com/yohimik/kit/pkg/logger"
)

const allocationRunCount = 1000

type disabledCall struct {
	name string
	call func()
}

func (c disabledCall) checkAllocations(t testing.TB) {
	t.Helper()
	if got := testing.AllocsPerRun(allocationRunCount, c.call); got != 0 {
		t.Fatalf("disabled %s allocated %.2f times", c.name, got)
	}
}

func disabledCalls(t testing.TB) []disabledCall {
	log := newLogger(t, logger.Options{Dependencies: logger.Dependencies{Output: io.Discard}})
	task := "release"
	id := 1024
	describe := func() any { return task }
	return []disabledCall{
		{"Debug", func() {
			log.Debug("poll", logger.Str("task", task), logger.Int("id", id), logger.Bool("done", false))
		}},
		{"Trace", func() {
			log.Trace("poll", logger.Str("task", task), logger.Int("id", id), logger.Bool("done", false))
		}},
		{"Lazy", func() { log.Debug("poll", logger.Lazy("task", describe)) }},
	}
}

func TestDisabledAllocations(t *testing.T) {
	for _, test := range disabledCalls(t) {
		test.checkAllocations(t)
	}
}

func BenchmarkDisabledCalls(b *testing.B) {
	for _, test := range disabledCalls(b) {
		b.Run(test.name, func(b *testing.B) {
			test.checkAllocations(b)
			b.ReportAllocs()
			for b.Loop() {
				test.call()
			}
		})
	}
}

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
