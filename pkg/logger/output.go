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

	defaultFormat             Format = ""
	invalidLevelFormat               = "logger: unsupported minimum level %d"
	invalidFormatMessage             = "logger: format must be json or text"
	conflictingFormatsMessage        = "logger: choose either Format or Formatter"
	writeFailureMessage              = "logger: cannot write event"
	invalidBatchSizeMessage          = "logger: batch size cannot be negative"
	invalidIntervalMessage           = "logger: flush interval cannot be negative"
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

// Options selects a destination and encoding. The zero value writes JSON
// at info and above to standard error. Hooks must support concurrent calls.
type Options struct {
	Level     Level
	Format    Format
	Output    io.Writer
	Formatter Formatterx
	Transform Transformx
	OnError   func(error)
	// Clock supplies event timestamps and defaults to clock.System.
	Clock clock.Clockx
	// IsStackOmitted suppresses automatic stack traces for error and fatal events.
	IsStackOmitted bool
	// BatchSize is the maximum events per write. Zero and one write immediately.
	BatchSize int
	// FlushInterval bounds the age of a pending batch. Zero disables the timer.
	FlushInterval time.Duration
}

// Config is the original name for Options.
type Config = Options

// New validates cfg and returns a logger. The caller owns the output.
func New(cfg Options) (*Logger, error) {
	if cfg.Level < LevelTrace || cfg.Level > LevelDisabled {
		return nil, fmt.Errorf(invalidLevelFormat, cfg.Level)
	}
	if cfg.BatchSize < noEvents {
		return nil, errors.New(invalidBatchSizeMessage)
	}
	if cfg.FlushInterval < noInterval {
		return nil, errors.New(invalidIntervalMessage)
	}
	if cfg.Output == nil {
		cfg.Output = os.Stderr
	}
	if cfg.Clock == nil {
		cfg.Clock = clock.NewSystem(clock.SystemOptions{})
	}
	if cfg.OnError == nil {
		cfg.OnError = reportFailure
	}
	r := &recorder{cfg: cfg}
	encode, err := r.newEncoder()
	if err != nil {
		return nil, err
	}
	r.encode = encode
	return &Logger{opts: WrapOptions{Backend: r}, isStackOmitted: cfg.IsStackOmitted}, nil
}

func reportFailure(error) {
	fmt.Fprintln(os.Stderr, writeFailureMessage)
}

type recorder struct {
	cfg    Options
	encode func(Record)
	mu     sync.Mutex
	batch  []byte
	count  int
	timer  *time.Timer
}

func (r *recorder) IsEnabled(level Level) bool { return level >= r.cfg.Level }

func (r *recorder) Log(level Level, message string, fields ...Field) {
	record := Record{Time: r.cfg.Clock.Now(), Level: level, Message: message, Fields: fields}
	if r.cfg.Transform != nil {
		record.Fields = slices.Clone(fields)
		record = r.cfg.Transform.Transform(record)
	}
	r.encode(record)
}

func (r *recorder) newEncoder() (func(Record), error) {
	if formatter := r.cfg.Formatter; formatter != nil {
		if r.cfg.Format != defaultFormat {
			return nil, errors.New(conflictingFormatsMessage)
		}
		return func(record Record) {
			line, err := formatter.Format(record)
			if err != nil {
				r.cfg.OnError(err)
				return
			}
			r.write(line)
		}, nil
	}
	switch r.cfg.Format {
	case defaultFormat, FormatJSON:
		return newJSONEncoder(r), nil
	case FormatText:
		return newTextEncoder(r), nil
	default:
		return nil, errors.New(invalidFormatMessage)
	}
}
