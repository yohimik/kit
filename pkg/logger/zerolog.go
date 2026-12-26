package logger

import (
	"fmt"
	"time"

	"github.com/rs/zerolog"
)

const (
	defaultTimeFormat = ""
	timeBufferBytes   = 64
	emptyTimeBytes    = 0
	emptyMessage      = ""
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
	layout := eventLayout{stamp: settings.TimeFormat, field: settings.TimeFormat, isEmptyMessageOmitted: settings.IsEmptyMessageOmitted}
	if settings.AreFieldsFirst {
		return newFieldsFirstEncoder(log, layout)
	}
	return newEventEncoder(log, layout)
}

// Pretty output shortens the event's own time and leaves time fields whole.
type eventLayout struct {
	stamp                 string
	field                 string
	isEmptyMessageOmitted bool
}

func (l eventLayout) appendMessage(event *zerolog.Event, message string) *zerolog.Event {
	if l.isEmptyMessageOmitted && message == emptyMessage {
		return event
	}
	return event.Str(messageKey, message)
}

func newEventEncoder(log zerolog.Logger, layout eventLayout) func(Record) {
	return func(record Record) {
		event := timeValue{key: timeKey, stamp: record.Time, layout: layout.stamp}.appendTo(log.Log().Str(levelKey, record.Level.String()))
		layout.appendMessage(event, record.Message)
		record.visitFields(func(field Field) { appendValue(event, field, layout.field) })
		event.Send()
	}
}

func newFieldsFirstEncoder(log zerolog.Logger, layout eventLayout) func(Record) {
	return func(record Record) {
		event := log.Log().Str(levelKey, record.Level.String())
		record.visitFields(func(field Field) { appendValue(event, field, layout.field) })
		layout.appendMessage(timeValue{key: timeKey, stamp: record.Time, layout: layout.stamp}.appendTo(event), record.Message).Send()
	}
}

// Zerolog reads its time layout from a process-wide variable. Format a
// configured layout here so loggers with different layouts can coexist.
type timeValue struct {
	key    string
	stamp  time.Time
	layout string
}

func (v timeValue) appendTo(event *zerolog.Event) *zerolog.Event {
	if v.layout == defaultTimeFormat {
		return event.Time(v.key, v.stamp)
	}
	var buffer [timeBufferBytes]byte
	return event.Bytes(v.key, v.stamp.AppendFormat(buffer[:emptyTimeBytes], v.layout))
}

func appendValue(event *zerolog.Event, field Field, layout string) {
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
		timeValue{key: field.Key, stamp: value, layout: layout}.appendTo(event)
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
	case []error:
		event.Errs(field.Key, value)
	case fmt.Stringer:
		// Zerolog would call String on a nil pointer with a value receiver.
		if isNilPointer(value) {
			event.Interface(field.Key, nil)
			return
		}
		event.Stringer(field.Key, value)
	default:
		event.Interface(field.Key, value)
	}
}
