package logger

import (
	"context"
	"log/slog"
	"time"
)

const noProgramCounter = 0

// Use the text handler's quoting rules without first decoding a JSON line.
func newTextEncoder(out *recorder) func(Record) {
	// TextHandler serializes writes and returns errors after unlocking.
	layout := out.opts.OverrideSettings.TimeFormat
	handler := slog.NewTextHandler(out, &slog.HandlerOptions{ReplaceAttr: newTextAttribute(layout)})
	return func(record Record) {
		entry := slog.NewRecord(record.Time, slog.Level(record.Level), record.Message, noProgramCounter)
		if record.Time.IsZero() {
			// The handler omits a zero record time. Keep the key for frozen clocks.
			entry.AddAttrs(slog.Time(timeKey, record.Time))
		}
		record.visitFields(func(field Field) {
			if field.Key == slog.MessageKey {
				field.Key = reservedKeyPrefix + field.Key
			}
			entry.AddAttrs(newTextField(field, layout))
		})
		if err := handler.Handle(context.Background(), entry); err != nil {
			out.opts.Dependencies.OnError(err)
		}
	}
}

// The text handler would print the raw bytes of a named byte slice.
// A time field follows the configured layout, as the event's own time does.
func newTextField(field Field, layout string) slog.Attr {
	switch value := field.Value.(type) {
	case HexBytes:
		return slog.String(field.Key, value.String())
	case time.Time:
		if layout != defaultTimeFormat {
			return slog.String(field.Key, value.Format(layout))
		}
	}
	return slog.Any(field.Key, field.Value)
}

func newTextAttribute(layout string) func([]string, slog.Attr) slog.Attr {
	return func(_ []string, attr slog.Attr) slog.Attr {
		switch attr.Key {
		case slog.TimeKey:
			if stamp, isTime := attr.Value.Any().(time.Time); isTime && layout != defaultTimeFormat {
				return slog.String(timeKey, stamp.Format(layout))
			}
		case slog.LevelKey:
			if level, ok := attr.Value.Any().(slog.Level); ok {
				return slog.String(levelKey, Level(level).String())
			}
		case slog.MessageKey:
			attr.Key = messageKey
		}
		return attr
	}
}
