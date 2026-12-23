package logger

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sync"
	"time"
)

// Format selects a built-in representation.
type Format string

const (
	FormatJSON Format = "json"
	FormatText Format = "text"

	defaultFormat             Format = ""
	invalidLevelFormat               = "logger: unsupported minimum level %d"
	invalidFormatMessage             = "logger: format must be json or text"
	conflictingFormatsMessage        = "logger: choose either Format or Formatter"
	writeFailureMessage              = "logger: cannot write event"
)

// Record contains the event and all inherited fields.
type Record struct {
	Time    time.Time
	Level   Level
	Message string
	Fields  []Field
}

// Formatterx returns one complete event, including any line terminator.
// Treat the record fields as read-only and copy any fields you retain.
type Formatterx interface {
	Format(Record) ([]byte, error)
}

// Transformx can edit the message and fields before formatting.
// The slice belongs to this event. Referenced field values remain shared.
type Transformx interface {
	Transform(Record) Record
}

// Config selects a destination and encoding. The zero value writes JSON
// at info and above to standard error. Hooks must support concurrent calls.
type Config struct {
	Level     Level
	Format    Format
	Output    io.Writer
	Formatter Formatterx
	Transform Transformx
	Now       func() time.Time
	OnError   func(error)
}

// New validates cfg and returns a logger. The caller owns the output.
func New(cfg Config) (*Logger, error) {
	if cfg.Level < LevelTrace || cfg.Level > LevelDisabled {
		return nil, fmt.Errorf(invalidLevelFormat, cfg.Level)
	}
	if cfg.Output == nil {
		cfg.Output = os.Stderr
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.OnError == nil {
		cfg.OnError = reportFailure
	}
	out := &destination{writer: checkedWriter{cfg.Output}, onError: cfg.OnError}
	write, err := newEncoder(cfg, out)
	if err != nil {
		return nil, err
	}
	return Wrap(&recorder{minimum: cfg.Level, now: cfg.Now, transform: cfg.Transform, write: write}), nil
}

func reportFailure(error) {
	fmt.Fprintln(os.Stderr, writeFailureMessage)
}

type recorder struct {
	minimum   Level
	now       func() time.Time
	transform Transformx
	write     func(Record)
}

func (r *recorder) IsEnabled(level Level) bool { return level >= r.minimum }

func (r *recorder) Log(level Level, message string, fields ...Field) {
	record := Record{Time: r.now(), Level: level, Message: message, Fields: fields}
	if r.transform != nil {
		record.Fields = slices.Clone(fields)
		record = r.transform.Transform(record)
	}
	r.write(record)
}

type destination struct {
	mu      sync.Mutex
	writer  checkedWriter
	onError func(error)
}

type checkedWriter struct{ io.Writer }

func (w checkedWriter) Write(line []byte) (int, error) {
	n, err := w.Writer.Write(line)
	if err == nil && n != len(line) {
		return n, io.ErrShortWrite
	}
	return n, err
}

// Run the error hook outside the writer lock.
func (d *destination) write(line []byte) {
	d.mu.Lock()
	_, err := d.writer.Write(line)
	d.mu.Unlock()
	if err != nil {
		d.onError(err)
	}
}

func newEncoder(cfg Config, out *destination) (func(Record), error) {
	if formatter := cfg.Formatter; formatter != nil {
		if cfg.Format != defaultFormat {
			return nil, errors.New(conflictingFormatsMessage)
		}
		return func(record Record) {
			line, err := formatter.Format(record)
			if err != nil {
				out.onError(err)
				return
			}
			out.write(line)
		}, nil
	}
	switch cfg.Format {
	case defaultFormat, FormatJSON:
		return newJSONEncoder(out), nil
	case FormatText:
		return newTextEncoder(out), nil
	default:
		return nil, errors.New(invalidFormatMessage)
	}
}
