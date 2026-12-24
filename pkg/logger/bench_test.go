package logger_test

import (
	"errors"
	"io"
	"testing"

	"github.com/yohimik/kit/pkg/logger"
)

func BenchmarkErrorStack(b *testing.B) {
	cause := errors.New("failed")
	for _, test := range []struct {
		name           string
		err            error
		isStackOmitted bool
	}{
		{"Omitted", cause, true},
		{"LogSite", cause, false},
		{"Captured", logger.WithStack(cause), false},
	} {
		b.Run(test.name, func(b *testing.B) {
			log := newLogger(b, logger.Options{
				OverrideSettings: logger.Settings{IsStackOmitted: test.isStackOmitted},
				Dependencies:     logger.Dependencies{Output: io.Discard},
			})
			fields := []logger.Field{logger.Err(test.err)}
			b.ReportAllocs()
			for b.Loop() {
				log.Error("read", fields...)
			}
		})
	}
}

func BenchmarkLog(b *testing.B) {
	for _, format := range []logger.Format{logger.FormatJSON, logger.FormatText} {
		b.Run(string(format), func(b *testing.B) {
			log := newLogger(b, logger.Options{
				OverrideSettings: logger.Settings{Format: format},
				Dependencies:     logger.Dependencies{Output: io.Discard},
			}).With(logger.Str("service", "api"))
			fields := []logger.Field{logger.Int("status", 200), logger.Bool("cached", true)}
			b.ReportAllocs()
			for b.Loop() {
				log.Info("done", fields...)
			}
		})
	}
}

func BenchmarkDisabled(b *testing.B) {
	log := newLogger(b, logger.Options{Dependencies: logger.Dependencies{Output: io.Discard}})
	b.ReportAllocs()
	for b.Loop() {
		log.Debug("disabled")
	}
}

func BenchmarkBatch(b *testing.B) {
	for _, test := range []struct {
		name string
		size int
	}{
		{"Immediate", 0}, {"Batch64", 64},
	} {
		b.Run(test.name, func(b *testing.B) {
			log := newLogger(b, logger.Options{
				OverrideSettings: logger.Settings{BatchSize: test.size},
				Dependencies:     logger.Dependencies{Output: io.Discard},
			})
			fields := []logger.Field{logger.Int("status", 200)}
			b.ReportAllocs()
			for b.Loop() {
				log.Info("done", fields...)
			}
			if err := log.Flush(); err != nil {
				b.Fatal(err)
			}
		})
	}
}
