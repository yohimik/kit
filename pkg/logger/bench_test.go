package logger_test

import (
	"io"
	"testing"

	"github.com/yohimik/kit/pkg/logger"
)

func BenchmarkLog(b *testing.B) {
	for _, format := range []logger.Format{logger.FormatJSON, logger.FormatText} {
		b.Run(string(format), func(b *testing.B) {
			log := newLogger(b, logger.Config{Output: io.Discard, Format: format}).With(logger.Str("service", "api"))
			fields := []logger.Field{logger.Int("status", 200), logger.Bool("cached", true)}
			b.ReportAllocs()
			for b.Loop() {
				log.Info("done", fields...)
			}
		})
	}
}

func BenchmarkDisabled(b *testing.B) {
	log := newLogger(b, logger.Config{Output: io.Discard})
	b.ReportAllocs()
	for b.Loop() {
		log.Debug("disabled")
	}
}
