package clock_test

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yohimik/kit/pkg/clock"
)

func TestEndToEndExpiration(t *testing.T) {
	zone := time.FixedZone("local test", -7*60*60)
	start := time.Date(2028, time.February, 28, 23, 59, 59, 0, zone)
	var mock clock.Mockx = clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: start}})
	var source clock.Clockx = mock
	deadline := source.Now().Add(time.Second)
	isExpired := func() bool { return !source.Now().Before(deadline) }

	if isExpired() {
		t.Fatal("already expired at start")
	}
	before := mock.Advance(time.Second - time.Nanosecond)
	if before != deadline.Add(-time.Nanosecond) || isExpired() {
		t.Fatal("expired before the deadline")
	}
	mock.Advance(time.Nanosecond)
	if !isExpired() || source.Now() != deadline || source.Now().Day() != 29 {
		t.Fatalf("deadline missed at %v", source.Now())
	}
	mock.Advance(-time.Second)
	if isExpired() || source.Now() != start {
		t.Fatalf("rewind returned %v", source.Now())
	}
	mock.Set(deadline.UTC())
	if source.Now() != deadline.UTC() || !isExpired() {
		t.Fatalf("replacing the location returned %v", source.Now())
	}
}

func TestEndToEndConcurrentAdvances(t *testing.T) {
	const writers, steps = 8, 500
	var mock clock.Mock
	if !mock.Now().IsZero() {
		t.Fatal("uninitialized clock must start at zero")
	}
	var group sync.WaitGroup
	for range writers {
		group.Go(func() {
			for range steps {
				before := mock.Now()
				if !mock.Advance(time.Nanosecond).After(before) {
					t.Error("concurrent advance moved backwards")
					return
				}
			}
		})
	}
	group.Wait()
	if got, want := mock.Now(), (time.Time{}).Add(writers*steps*time.Nanosecond); got != want {
		t.Fatalf("lost updates: got %v, want %v", got, want)
	}
}

func TestEndToEndCachedSamples(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var system clock.Clockx = clock.NewSystem(clock.SystemOptions{})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		start := system.Now()
		cache, err := clock.NewCached(ctx, clock.CachedOptions{OverrideSettings: clock.CachedSettings{Interval: time.Second}})
		if err != nil {
			t.Fatal(err)
		}
		defer cache.Close()
		var source clock.Clockx = cache
		time.Sleep(time.Second - time.Nanosecond)
		if got := source.Now(); !got.Equal(start) || !got.Before(system.Now()) || got.Location() != time.Local {
			t.Fatalf("unexpected first sample %v at %v", got, system.Now())
		}
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		last := source.Now()
		if !last.Equal(system.Now()) {
			t.Fatalf("sample %v at first refresh, want %v", last, system.Now())
		}
		cancel()
		synctest.Wait()
		time.Sleep(time.Minute)
		synctest.Wait()
		if source.Now() != last {
			t.Fatal("refresh continued after cancellation")
		}
	})
}

func TestEndToEndCachedClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache, err := clock.NewCached(t.Context(), clock.CachedOptions{OverrideSettings: clock.CachedSettings{Interval: time.Millisecond}})
		if err != nil {
			t.Fatal(err)
		}
		var group sync.WaitGroup
		for range 8 {
			group.Go(cache.Close)
		}
		group.Wait()
		last := cache.Now()
		time.Sleep(time.Second)
		synctest.Wait()
		if cache.Now() != last {
			t.Fatal("refresh continued after Close")
		}
	})
}

func TestEndToEndInvalidCache(t *testing.T) {
	for _, interval := range []time.Duration{0, -time.Nanosecond} {
		if cache, err := clock.NewCached(t.Context(), clock.CachedOptions{OverrideSettings: clock.CachedSettings{Interval: interval}}); err == nil || cache != nil {
			t.Fatalf("accepted interval %v", interval)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if cache, err := clock.NewCached(ctx, clock.CachedOptions{OverrideSettings: clock.CachedSettings{Interval: time.Hour}}); err != context.Canceled || cache != nil {
		t.Fatalf("canceled constructor returned %v, %v", cache, err)
	}
}

func TestEndToEndLazyRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache, err := clock.NewCached(t.Context(), clock.CachedOptions{OverrideSettings: clock.CachedSettings{Interval: time.Second}})
		if err != nil {
			t.Fatal(err)
		}
		var source clock.Cachedx = cache
		defer source.Close()
		time.Sleep(10*time.Second + time.Millisecond)
		synctest.Wait()
		want := time.Now()
		var readers sync.WaitGroup
		for range 64 {
			readers.Go(func() {
				if got := source.Now(); !got.Equal(want) {
					t.Errorf("first read after idle returned %v, want %v", got, want)
				}
			})
		}
		readers.Wait()
		time.Sleep(time.Second - time.Nanosecond)
		if !source.Now().Equal(want) {
			t.Fatal("refresh interval did not start at the last sample")
		}
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		source.Close()
		if !source.Now().Equal(want) {
			t.Fatal("closing an expired cache changed its sample")
		}
	})
}

func TestEndToEndIdleClocks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		start := time.Now()
		var clocks []clock.Cachedx
		for range 128 {
			cache, err := clock.NewCached(ctx, clock.CachedOptions{OverrideSettings: clock.CachedSettings{Interval: time.Millisecond}})
			if err != nil {
				t.Fatal(err)
			}
			clocks = append(clocks, cache)
		}
		time.Sleep(time.Hour)
		synctest.Wait()
		cancel()
		for _, cache := range clocks {
			if !cache.Now().Equal(start) {
				t.Fatal("idle clock refreshed without a read")
			}
			cache.Close()
		}
	})
}

func TestEndToEndConcurrentStopAndRefresh(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cache, err := clock.NewCached(ctx, clock.CachedOptions{OverrideSettings: clock.CachedSettings{Interval: time.Nanosecond}})
	if err != nil {
		t.Fatal(err)
	}
	var readers sync.WaitGroup
	for range 8 {
		readers.Go(func() {
			for range 500 {
				if cache.Now().IsZero() {
					t.Error("lost the published sample")
					return
				}
			}
		})
	}
	readers.Go(cancel)
	cache.Close()
	last := cache.Now()
	readers.Wait()
	if got := cache.Now(); got != last {
		t.Fatalf("timestamp changed after Close from %v to %v", last, got)
	}
}

func TestEndToEndUninitializedCache(t *testing.T) {
	var cache clock.Cached
	cache.Close()
	if got := cache.Now(); !got.Equal(time.Unix(0, 0)) {
		t.Fatalf("zero cache returned %v", got)
	}
}

func TestEndToEndCancelAfterExpiryBeforeRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		cache, err := clock.NewCached(ctx, clock.CachedOptions{OverrideSettings: clock.CachedSettings{Interval: time.Second}})
		if err != nil {
			t.Fatal(err)
		}
		defer cache.Close()
		frozen := cache.Now()
		time.Sleep(time.Second)
		synctest.Wait()
		cancel()
		// Cancellation must freeze the last sample even before its callback runs.
		if got := cache.Now(); got != frozen {
			t.Fatalf("refreshed after cancellation: got %v, want %v", got, frozen)
		}
		synctest.Wait()
		time.Sleep(time.Hour)
		if cache.Now() != frozen {
			t.Fatal("canceled clock rearmed its timer")
		}
	})
}
