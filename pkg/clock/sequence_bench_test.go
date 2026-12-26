package clock

import (
	"runtime"
	"testing"
	"time"
)

func BenchmarkCachedExtended(b *testing.B) {
	var cache Cached
	cache.publish(time.Unix(-epochOffsetSeconds-1, 123456789))
	b.ReportAllocs()
	for b.Loop() {
		runtime.KeepAlive(cache.Now())
	}
}

func BenchmarkParallelCachedExtended(b *testing.B) {
	var cache Cached
	cache.publish(time.Unix(-epochOffsetSeconds-1, 123456789))
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			runtime.KeepAlive(cache.Now())
		}
	})
}

func BenchmarkParallelCachedExpiry(b *testing.B) {
	cache, err := NewCached(b.Context(), CachedOptions{OverrideSettings: CachedSettings{Interval: time.Hour}})
	if err != nil {
		b.Fatal(err)
	}
	defer cache.Close()
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			cache.expire()
			runtime.KeepAlive(cache.Now())
		}
	})
}
