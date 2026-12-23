package logger

import (
	"time"

	"github.com/rs/zerolog"
)

type jsonWriter struct{ out *destination }

// The destination handles failures locally so zerolog's global hook stays untouched.
func (w jsonWriter) Write(line []byte) (int, error) {
	w.out.write(line)
	return len(line), nil
}

func newJSONEncoder(out *destination) func(Record) {
	log := zerolog.New(jsonWriter{out: out})
	return func(record Record) {
		event := log.Log().Str(levelKey, record.Level.String()).Time(timeKey, record.Time).Str(messageKey, record.Message)
		record.visitFields(func(field Field) { appendValue(event, field) })
		event.Send()
	}
}

func appendValue(event *zerolog.Event, field Field) {
	switch value := field.Value.(type) {
	case string:
		event.Str(field.Key, value)
	case int:
		event.Int(field.Key, value)
	case int64:
		event.Int64(field.Key, value)
	case uint64:
		event.Uint64(field.Key, value)
	case float64:
		event.Float64(field.Key, value)
	case bool:
		event.Bool(field.Key, value)
	case time.Time:
		event.Time(field.Key, value)
	case time.Duration:
		event.Dur(field.Key, value)
	case error:
		event.AnErr(field.Key, value)
	default:
		event.Interface(field.Key, value)
	}
}
