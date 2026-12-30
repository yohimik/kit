package benchmarks

import (
	"bytes"
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/yohimik/kit/pkg/clock"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	statusCode   = 200
	eventMessage = "done"
	statusKey    = "status"
)

var stamp = time.Unix(100, 0).UTC()

func kitEvent(t testing.TB, out io.Writer) func() {
	log, err := logger.New(logger.Options{
		Dependencies: logger.Dependencies{Output: out, Clock: clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: stamp}})},
	})
	if err != nil {
		t.Fatal(err)
	}
	fields := []logger.Field{logger.Int(statusKey, statusCode)}
	return func() { log.Info(eventMessage, fields...) }
}

func directEvent(_ testing.TB, out io.Writer) func() {
	log := zerolog.New(zerolog.SyncWriter(out))
	return func() { log.Info().Time("time", stamp).Int(statusKey, statusCode).Msg(eventMessage) }
}

var encoders = []struct {
	name     string
	newEvent func(testing.TB, io.Writer) func()
}{
	{"Kit", kitEvent},
	{"Zerolog", directEvent},
}

func TestEndToEndJSONEvent(t *testing.T) {
	for _, encoder := range encoders {
		t.Run(encoder.name, func(t *testing.T) {
			var out bytes.Buffer
			encoder.newEvent(t, &out)()
			var event struct {
				Level, Message string
				Time           time.Time
				Status         int
			}
			if err := json.Unmarshal(out.Bytes(), &event); err != nil {
				t.Fatal(err)
			}
			if event.Level != "info" || event.Message != eventMessage || !stamp.Equal(event.Time) || event.Status != statusCode {
				t.Fatalf("event %+v", event)
			}
		})
	}
}

func BenchmarkJSONEvent(b *testing.B) {
	for _, encoder := range encoders {
		b.Run(encoder.name, func(b *testing.B) {
			write := encoder.newEvent(b, io.Discard)
			b.ReportAllocs()
			for b.Loop() {
				write()
			}
		})
	}
}
