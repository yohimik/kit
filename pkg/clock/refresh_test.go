package clock

import (
	"sync"
	"testing"
	"time"
)

// Simulate the timer callback once per operation so the average cannot
// round a rare allocation down to zero. Include the timer reset.
func BenchmarkCachedRefresh(b *testing.B) {
	cache, err := NewCached(b.Context(), CachedOptions{OverrideSettings: CachedSettings{Interval: time.Hour}})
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
	cache, err := NewCached(t.Context(), CachedOptions{OverrideSettings: CachedSettings{Interval: time.Hour}})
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
	const earliest = -epochOffsetSeconds
	const latest = int64(maxPackedSeconds) - epochOffsetSeconds
	for _, test := range []struct {
		name          string
		first, second int64
	}{
		{"packed", earliest, latest},
		{"extended", earliest - 1, latest + 1},
		{"mixed", earliest, latest + 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			testPublication(t, time.Unix(test.first, int64(time.Second)-1), time.Unix(test.second, 0))
		})
	}
}

func testPublication(t *testing.T, first, second time.Time) {
	var cache Cached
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
		for _, sample := range [...]time.Time{second, first} {
			cache.sequence.Add(writerBit)
			cache.publish(sample)
			cache.sequence.Add(writerBit)
		}
	}
	group.Wait()
}

func TestEndToEndGenerationWrap(t *testing.T) {
	cache, err := NewCached(t.Context(), CachedOptions{OverrideSettings: CachedSettings{Interval: time.Hour}})
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	cache.sequence.Store(^uint64(0) - 1)
	cache.expire()
	sample := cache.Now()
	if cache.sequence.Load() != 0 || cache.Now() != sample || sample.IsZero() {
		t.Fatalf("unstable sample after wrap: %v", sample)
	}
}

func TestEndToEndCloseReleasesGeneration(t *testing.T) {
	cache, err := NewCached(t.Context(), CachedOptions{OverrideSettings: CachedSettings{Interval: time.Hour}})
	if err != nil {
		t.Fatal(err)
	}
	before := cache.Now()
	stop := cache.stopClose
	cache.stopClose = func() bool {
		if cache.sequence.Load()&writerBit != 0 {
			t.Error("context detach ran while the writer owned the sample")
		}
		return stop()
	}
	cache.Close()
	if cache.timer != nil || cache.done != nil || cache.stopClose != nil || cache.Now() != before {
		t.Fatal("close retained resources or changed the sample")
	}
}

func TestEndToEndReadAndCloseDuringPublication(t *testing.T) {
	cache, err := NewCached(t.Context(), CachedOptions{OverrideSettings: CachedSettings{Interval: time.Hour}})
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()

	// Pause a writer between the two components of an extended timestamp.
	want := time.Unix(-epochOffsetSeconds-1, 123)
	cache.sequence.Add(writerBit)
	cache.current.Store(extendedSample)
	cache.seconds.Store(want.Unix())

	var started, finished sync.WaitGroup
	started.Add(2)
	var got time.Time
	finished.Go(func() {
		started.Done()
		got = cache.Now()
	})
	finished.Go(func() {
		started.Done()
		cache.Close()
	})
	started.Wait()
	cache.nanos.Store(int32(want.Nanosecond()))
	cache.sequence.Add(writerBit)
	finished.Wait()

	if got != want || cache.Now() != want || cache.timer != nil {
		t.Fatalf("read %v, frozen %v, want %v", got, cache.Now(), want)
	}
}
