package clock_test

import (
	"fmt"
	"time"

	"github.com/yohimik/kit/pkg/clock"
)

func ExampleNewMock() {
	source := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Date(2028, 2, 28, 12, 0, 0, 0, time.UTC)}})
	deadline := source.Now().Add(time.Hour)
	expired := func(c clock.Clockx) bool { return !c.Now().Before(deadline) }

	fmt.Println(expired(source))
	source.Advance(time.Hour)
	fmt.Println(expired(source))
	source.Set(deadline.Add(-time.Nanosecond))
	fmt.Println(expired(source))
	// Output:
	// false
	// true
	// false
}
