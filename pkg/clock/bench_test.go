package clock_test

import (
	"testing"
	"time"

	"github.com/yohimik/kit/pkg/clock"
)

func BenchmarkNow(b *testing.B) {
	cache, err := clock.NewCached(b.Context(), time.Millisecond)
	if err != nil {
		b.Fatal(err)
	}
	defer cache.Close()
	for _, tc := range []struct {
		name   string
		source clock.Clockx
	}{
		{"System", clock.System{}},
		{"Cached", cache},
		{"Mock", clock.NewMock(time.Now())},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				tc.source.Now()
			}
		})
	}
}

func BenchmarkMockAdvance(b *testing.B) {
	mock := clock.NewMock(time.Now())
	b.ReportAllocs()
	for b.Loop() {
		mock.Advance(time.Second)
	}
}
