package logger_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/yohimik/kit/pkg/clock"
	"github.com/yohimik/kit/pkg/logger"
)

type region struct{ name string }

func (r region) String() string { return "region(" + r.name + ")" }

type stringFixture struct{ Value string }

func (s stringFixture) String() string { return "string " + s.Value }

func TestEndToEndAnyUsesDynamicType(t *testing.T) {
	fields := []logger.Field{
		logger.Any("bytes", []byte("AB")),
		logger.Any("duration", 1500*time.Microsecond),
		logger.Any("stringer", stringFixture{Value: "fixture"}),
		logger.Any("failure", errors.New("fixture failure")),
	}
	for _, test := range []struct {
		name     string
		settings logger.Settings
		want     string
	}{
		{"JSON", logger.Settings{},
			`{"level":"info","time":"2026-01-02T03:04:05Z","message":"probe","bytes":"AB","duration":1.5,"stringer":"string fixture","failure":"fixture failure"}`},
		{"fields first", logger.Settings{AreFieldsFirst: true},
			`{"level":"info","bytes":"AB","duration":1.5,"stringer":"string fixture","failure":"fixture failure","time":"2026-01-02T03:04:05Z","message":"probe"}`},
		{"text", logger.Settings{Format: logger.FormatText},
			`time=2026-01-02T03:04:05.000Z level=info message=probe bytes="AB" duration=1.5ms stringer="string fixture" failure="fixture failure"`},
		{"pretty", logger.Settings{Format: logger.FormatPretty},
			`03:04:05 INF probe bytes=AB duration=1.5 failure="fixture failure" stringer="string fixture"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := writeEvent(t, test.settings, "probe", fields...); got != test.want+"\n" {
				t.Fatalf("wrote %q, want %q", got, test.want+"\n")
			}
		})
	}
}

func writeEvent(t *testing.T, settings logger.Settings, message string, fields ...logger.Field) string {
	t.Helper()
	var output bytes.Buffer
	settings.IsColorOmitted = true
	log := newLogger(t, logger.Options{
		OverrideSettings: settings,
		Dependencies: logger.Dependencies{
			Output: &output,
			Clock:  clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)}}),
		},
	})
	log.Info(message, fields...)
	return output.String()
}

func TestEndToEndTimeFieldsFollowTimeFormat(t *testing.T) {
	deadline := logger.Time("deadline", time.Date(2026, time.January, 2, 3, 4, 5, 600700800, time.UTC))
	for _, test := range []struct {
		name     string
		settings logger.Settings
		want     string
	}{
		{"JSON", logger.Settings{TimeFormat: time.RFC3339Nano},
			`{"level":"info","time":"2026-01-02T03:04:05Z","message":"leased","deadline":"2026-01-02T03:04:05.6007008Z"}` + "\n"},
		{"fields first", logger.Settings{TimeFormat: time.RFC3339Nano, AreFieldsFirst: true},
			`{"level":"info","deadline":"2026-01-02T03:04:05.6007008Z","time":"2026-01-02T03:04:05Z","message":"leased"}` + "\n"},
		{"default JSON", logger.Settings{},
			`{"level":"info","time":"2026-01-02T03:04:05Z","message":"leased","deadline":"2026-01-02T03:04:05Z"}` + "\n"},
		{"text", logger.Settings{Format: logger.FormatText, TimeFormat: time.RFC3339Nano},
			"time=2026-01-02T03:04:05Z level=info message=leased deadline=2026-01-02T03:04:05.6007008Z\n"},
		{"default text", logger.Settings{Format: logger.FormatText},
			"time=2026-01-02T03:04:05.000Z level=info message=leased deadline=2026-01-02T03:04:05.600Z\n"},
		{"pretty", logger.Settings{Format: logger.FormatPretty, TimeFormat: time.RFC3339Nano},
			"2026-01-02T03:04:05Z INF leased deadline=2026-01-02T03:04:05.6007008Z\n"},
		{"default pretty", logger.Settings{Format: logger.FormatPretty},
			"03:04:05 INF leased deadline=2026-01-02T03:04:05Z\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := writeEvent(t, test.settings, "leased", deadline); got != test.want {
				t.Fatalf("wrote %q, want %q", got, test.want)
			}
		})
	}
}

func TestEndToEndReservedKeysAreKept(t *testing.T) {
	fields := []logger.Field{
		logger.Str("message", "x"), logger.Int("level", 3), logger.Str("time", "noon"), logger.Str("msg", "y"),
	}
	for _, test := range []struct {
		name     string
		settings logger.Settings
		want     string
	}{
		{"JSON", logger.Settings{},
			`{"level":"info","time":"2026-01-02T03:04:05Z","message":"m","fields.message":"x","fields.level":3,"fields.time":"noon","msg":"y"}` + "\n"},
		{"text", logger.Settings{Format: logger.FormatText},
			"time=2026-01-02T03:04:05.000Z level=info message=m fields.message=x fields.level=3 fields.time=noon fields.msg=y\n"},
		{"pretty", logger.Settings{Format: logger.FormatPretty},
			"03:04:05 INF m fields.level=3 fields.message=x fields.time=noon msg=y\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := writeEvent(t, test.settings, "m", fields...); got != test.want {
				t.Fatalf("wrote %q, want %q", got, test.want)
			}
		})
	}
}

func TestEndToEndEmptyMessageOmitted(t *testing.T) {
	for _, test := range []struct {
		name     string
		settings logger.Settings
		message  string
		want     string
	}{
		{"omitted", logger.Settings{IsEmptyMessageOmitted: true}, "",
			`{"level":"info","time":"2026-01-02T03:04:05Z","a":"b"}` + "\n"},
		{"fields first", logger.Settings{IsEmptyMessageOmitted: true, AreFieldsFirst: true}, "",
			`{"level":"info","a":"b","time":"2026-01-02T03:04:05Z"}` + "\n"},
		{"kept by default", logger.Settings{}, "",
			`{"level":"info","time":"2026-01-02T03:04:05Z","message":"","a":"b"}` + "\n"},
		{"present", logger.Settings{IsEmptyMessageOmitted: true}, "m",
			`{"level":"info","time":"2026-01-02T03:04:05Z","message":"m","a":"b"}` + "\n"},
		{"pretty", logger.Settings{IsEmptyMessageOmitted: true, Format: logger.FormatPretty}, "",
			"03:04:05 INF a=b\n"},
		{"text", logger.Settings{IsEmptyMessageOmitted: true, Format: logger.FormatText}, "",
			`time=2026-01-02T03:04:05.000Z level=info message="" a=b` + "\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := writeEvent(t, test.settings, test.message, logger.Str("a", "b")); got != test.want {
				t.Fatalf("wrote %q, want %q", got, test.want)
			}
		})
	}
}

func TestEndToEndStringersAndErrorLists(t *testing.T) {
	failures := []error{errors.New("x"), nil, errors.New("y")}
	var missing *region
	for _, fields := range [][]logger.Field{
		{logger.Stringer("where", region{"west"}), logger.Errs("critical", failures)},
		{logger.Any("where", region{"west"}), logger.Any("critical", failures)},
	} {
		want := `{"level":"info","time":"2026-01-02T03:04:05Z","message":"m","where":"region(west)","critical":["x",null,"y"]}` + "\n"
		if got := writeEvent(t, logger.Settings{}, "m", fields...); got != want {
			t.Fatalf("wrote %q, want %q", got, want)
		}
	}
	if got := writeEvent(t, logger.Settings{}, "m", logger.Stringer("where", missing), logger.Stringer("none", nil)); !strings.Contains(got, `"where":null,"none":null`) {
		t.Fatalf("a nil stringer wrote %q", got)
	}
	text := writeEvent(t, logger.Settings{Format: logger.FormatText}, "m", logger.Stringer("where", region{"west"}), logger.Errs("critical", failures[:1]))
	if !strings.Contains(text, "where=region(west) critical=[x]") {
		t.Fatalf("text wrote %q", text)
	}
}
