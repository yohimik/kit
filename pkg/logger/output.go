package logger

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/yohimik/kit/pkg/clock"
)

// Format selects a built-in representation.
type Format string

const (
	FormatJSON Format = "json"
	FormatText Format = "text"
	// FormatPretty writes colored console lines for people to read.
	FormatPretty Format = "pretty"

	defaultFormat Format = ""
)

const (
	invalidLevelFormat        = "logger: unsupported minimum level %d"
	invalidFormatMessage      = "logger: format must be json, text or pretty"
	conflictingFormatsMessage = "logger: choose either Format or Formatter"
	writeFailureFormat        = "logger: cannot write event: %v\n"
	invalidBatchSizeMessage   = "logger: batch size cannot be negative"
	invalidIntervalMessage    = "logger: flush interval cannot be negative"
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

// Options configures a logger. Its zero value writes JSON at info and above to standard error.
type Options struct {
	OverrideSettings Settings
	Dependencies     Dependencies
}

// Settings controls filtering, encoding, traces and batching.
type Settings struct {
	Level  Level
	Format Format
	// TimeFormat is a time layout such as time.RFC3339Nano for event
	// timestamps and Time fields.
	// Empty writes RFC 3339 seconds in JSON, RFC 3339 milliseconds in text
	// and the time of day in pretty output.
	TimeFormat string
	// AreFieldsFirst moves the fields of a JSON event before time and
	// message, the order zerolog writes. The default puts them last.
	AreFieldsFirst bool
	// IsEmptyMessageOmitted leaves the message key out of a JSON event
	// whose message is empty. Text always writes the key.
	IsEmptyMessageOmitted bool
	// IsColorOmitted writes pretty events without ANSI colors, as a nonempty NO_COLOR does.
	IsColorOmitted bool
	// IsStackOmitted suppresses automatic stack traces for error and fatal events.
	IsStackOmitted bool
	// BatchSize is the maximum events per write. Zero and one write immediately.
	BatchSize int
	// FlushInterval bounds the age of a pending batch. Zero disables the timer.
	FlushInterval time.Duration
}

// Dependencies supplies the destination, clock and hooks. Hooks must support concurrent calls.
type Dependencies struct {
	// Output defaults to standard error and remains owned by the caller.
	Output io.Writer
	// Clock supplies event timestamps and defaults to clock.System.
	Clock     clock.Clockx
	Formatter Formatterx
	Transform Transformx
	OnError   func(error)
}

// New validates the settings and fills missing dependencies. The caller owns the output.
func New(opts Options) (*Logger, error) {
	if err := opts.OverrideSettings.validate(); err != nil {
		return nil, err
	}
	opts.Dependencies.fillDefaults()
	r := &recorder{opts: opts}
	encode, err := r.newEncoder()
	if err != nil {
		return nil, err
	}
	r.encode = encode
	return &Logger{opts: WrapOptions{
		OverrideSettings: WrapSettings{IsStackOmitted: opts.OverrideSettings.IsStackOmitted},
		Dependencies:     WrapDependencies{Backend: r},
	}}, nil
}

func (s Settings) validate() error {
	if s.Level < LevelTrace || s.Level > LevelDisabled {
		return fmt.Errorf(invalidLevelFormat, s.Level)
	}
	if s.BatchSize < noEvents {
		return errors.New(invalidBatchSizeMessage)
	}
	if s.FlushInterval < noInterval {
		return errors.New(invalidIntervalMessage)
	}
	return nil
}

func (d *Dependencies) fillDefaults() {
	if d.Output == nil {
		d.Output = os.Stderr
	}
	if d.Clock == nil {
		d.Clock = clock.NewSystem(clock.SystemOptions{})
	}
	if d.OnError == nil {
		d.OnError = reportFailure
	}
}

func reportFailure(err error) {
	fmt.Fprintf(os.Stderr, writeFailureFormat, err)
}

type recorder struct {
	opts   Options
	encode func(Record)
	mu     sync.Mutex
	batch  []byte
	count  int
	timer  *time.Timer
}

func (r *recorder) IsEnabled(level Level) bool { return level >= r.opts.OverrideSettings.Level }

func (r *recorder) Log(level Level, message string, fields ...Field) {
	record := Record{Time: r.opts.Dependencies.Clock.Now(), Level: level, Message: message, Fields: fields}
	if r.opts.Dependencies.Transform != nil {
		record.Fields = slices.Clone(fields)
		record = r.opts.Dependencies.Transform.Transform(record)
	}
	r.encode(record)
}

func (r *recorder) newEncoder() (func(Record), error) {
	if formatter := r.opts.Dependencies.Formatter; formatter != nil {
		if r.opts.OverrideSettings.Format != defaultFormat {
			return nil, errors.New(conflictingFormatsMessage)
		}
		return func(record Record) {
			line, err := formatter.Format(record)
			if err != nil {
				r.opts.Dependencies.OnError(err)
				return
			}
			r.write(line)
		}, nil
	}
	switch r.opts.OverrideSettings.Format {
	case defaultFormat, FormatJSON:
		return newJSONEncoder(r), nil
	case FormatText:
		return newTextEncoder(r), nil
	case FormatPretty:
		return newPrettyEncoder(r), nil
	default:
		return nil, errors.New(invalidFormatMessage)
	}
}
