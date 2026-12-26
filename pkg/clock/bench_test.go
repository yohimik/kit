package clock_test

import (
	"runtime"
	"testing"
	"time"

	"github.com/yohimik/kit/pkg/clock"
)

func BenchmarkNow(b *testing.B) {
	cache, err := clock.NewCached(b.Context(), clock.CachedOptions{OverrideSettings: clock.CachedSettings{Interval: time.Millisecond}})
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
		{"Mock", clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Now()}})},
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
	mock := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Now()}})
	b.ReportAllocs()
	for b.Loop() {
		mock.Advance(time.Second)
	}
}

func BenchmarkCachedLifecycle(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		cache, err := clock.NewCached(b.Context(), clock.CachedOptions{OverrideSettings: clock.CachedSettings{Interval: time.Hour}})
		if err != nil {
			b.Fatal(err)
		}
		cache.Close()
	}
}

func BenchmarkParallelCachedNow(b *testing.B) {
	cache, err := clock.NewCached(b.Context(), clock.CachedOptions{OverrideSettings: clock.CachedSettings{Interval: time.Millisecond}})
	if err != nil {
		b.Fatal(err)
	}
	defer cache.Close()
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			runtime.KeepAlive(cache.Now())
		}
	})
}

func BenchmarkParallelClockx(b *testing.B) {
	cache, err := clock.NewCached(b.Context(), clock.CachedOptions{OverrideSettings: clock.CachedSettings{Interval: time.Millisecond}})
	if err != nil {
		b.Fatal(err)
	}
	defer cache.Close()
	benchmarkParallelReads(b, cache)
}

func benchmarkParallelReads(b *testing.B, source clock.Clockx) {
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			runtime.KeepAlive(source.Now())
		}
	})
}
