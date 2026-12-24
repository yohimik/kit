package logger

import (
	"time"

	"github.com/rs/zerolog"
)

const (
	defaultTimeFormat = ""
	timeBufferBytes   = 64
	emptyTimeBytes    = 0
)

type jsonWriter struct{ out *recorder }

// The destination handles failures locally so zerolog's global hook stays untouched.
func (w jsonWriter) Write(line []byte) (int, error) {
	w.out.write(line)
	return len(line), nil
}

func newJSONEncoder(out *recorder) func(Record) {
	settings := out.opts.OverrideSettings
	log := zerolog.New(jsonWriter{out: out})
	if settings.AreFieldsFirst {
		return newFieldsFirstEncoder(log, settings.TimeFormat)
	}
	return newEventEncoder(log, settings.TimeFormat)
}

func newEventEncoder(log zerolog.Logger, layout string) func(Record) {
	return func(record Record) {
		event := appendTime(log.Log().Str(levelKey, record.Level.String()), record.Time, layout)
		event.Str(messageKey, record.Message)
		record.visitFields(func(field Field) { appendValue(event, field) })
		event.Send()
	}
}

func newFieldsFirstEncoder(log zerolog.Logger, layout string) func(Record) {
	return func(record Record) {
		event := log.Log().Str(levelKey, record.Level.String())
		record.visitFields(func(field Field) { appendValue(event, field) })
		appendTime(event, record.Time, layout).Str(messageKey, record.Message).Send()
	}
}

// Zerolog reads its time layout from a process-wide variable. Format a
// configured layout here so loggers with different layouts can coexist.
func appendTime(event *zerolog.Event, stamp time.Time, layout string) *zerolog.Event {
	if layout == defaultTimeFormat {
		return event.Time(timeKey, stamp)
	}
	var buffer [timeBufferBytes]byte
	return event.Bytes(timeKey, stamp.AppendFormat(buffer[:emptyTimeBytes], layout))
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
	case []string:
		event.Strs(field.Key, value)
	case []byte:
		event.Bytes(field.Key, value)
	case HexBytes:
		event.Hex(field.Key, value)
	default:
		event.Interface(field.Key, value)
	}
}
