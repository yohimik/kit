package clock

import (
	"sync"
	"testing"
	"time"
)

// Simulate the timer callback once per operation so the average cannot
// round a rare allocation down to zero. Include the timer reset.
func BenchmarkCachedRefresh(b *testing.B) {
	cache, err := NewCached(b.Context(), CachedOptions{Interval: time.Hour})
	if err != nil {
		b.Fatal(err)
	}
	defer cache.Close()
	b.ReportAllocs()
	for b.Loop() {
		cache.expire()
		cache.Now()
	}
}

func TestEndToEndSampleRange(t *testing.T) {
	var cache Cached
	const first = -epochOffsetSeconds
	const last = int64(maxPackedSeconds) - epochOffsetSeconds
	for _, seconds := range []int64{first - 1, first, -1, 0, 1, 1 << 32, last, last + 1} {
		for _, nanos := range []int64{0, 1, int64(time.Second) - 1} {
			want := time.Unix(seconds, nanos)
			cache.publish(want)
			isExtended := seconds < first || seconds > last
			if (cache.current.Load() == extendedSample) != isExtended {
				t.Fatalf("unexpected encoding for %v", want)
			}
			if got := cache.Now(); got != want {
				t.Fatalf("published %v, got %v", want, got)
			}
		}
	}
}

func TestEndToEndLateExpiry(t *testing.T) {
	cache, err := NewCached(t.Context(), CachedOptions{Interval: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	last := cache.Now()
	cache.Close()
	// Timer.Stop cannot retract an already scheduled callback.
	cache.expire()
	if got := cache.Now(); got != last {
		t.Fatalf("late expiry changed the frozen sample from %v to %v", last, got)
	}
}

func TestEndToEndSamplePublication(t *testing.T) {
	var cache Cached
	first := time.Unix(-epochOffsetSeconds, int64(time.Second)-1)
	second := time.Unix(int64(maxPackedSeconds)-epochOffsetSeconds, 0)
	cache.publish(first)
	var group sync.WaitGroup
	start := make(chan struct{})
	for range 8 {
		group.Go(func() {
			<-start
			for range 2048 {
				if got := cache.Now(); got != first && got != second {
					t.Errorf("observed a torn timestamp %v", got)
					return
				}
			}
		})
	}
	close(start)
	for range 1024 {
		cache.mu.Lock()
		cache.publish(second)
		cache.publish(first)
		cache.mu.Unlock()
	}
	group.Wait()
}
