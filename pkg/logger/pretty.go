package logger

import (
	"cmp"
	"os"

	"github.com/rs/zerolog"
)

const (
	noColorVariable   = "NO_COLOR"
	noColorUnset      = ""
	prettyTimeFormat  = "15:04:05"
	prettyTimeColor   = "\x1b[90m"
	prettyColorReset  = "\x1b[0m"
	prettyMissingTime = ""
)

// The console writer decodes each JSON event again, so this format suits
// terminals and not high-volume output.
func newPrettyEncoder(out *recorder) func(Record) {
	settings := out.opts.OverrideSettings
	isPlain := settings.IsColorOmitted || os.Getenv(noColorVariable) != noColorUnset
	console := zerolog.ConsoleWriter{
		Out:             jsonWriter{out: out},
		NoColor:         isPlain,
		FormatTimestamp: formatPrettyTime(isPlain),
	}
	return newEventEncoder(zerolog.New(console), eventLayout{
		stamp:                 cmp.Or(settings.TimeFormat, prettyTimeFormat),
		field:                 settings.TimeFormat,
		isEmptyMessageOmitted: settings.IsEmptyMessageOmitted,
	})
}

// The event already carries the configured layout. Parsing it again with
// zerolog's process-wide layout could fail or change it.
func formatPrettyTime(isPlain bool) zerolog.Formatter {
	return func(value any) string {
		stamp, isText := value.(string)
		if !isText {
			return prettyMissingTime
		}
		if isPlain {
			return stamp
		}
		return prettyTimeColor + stamp + prettyColorReset
	}
}
