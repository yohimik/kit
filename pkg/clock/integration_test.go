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
	mock := clock.NewMock(start)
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
		var system clock.Clockx = clock.System{}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		start := system.Now()
		cache, err := clock.NewCached(ctx, time.Second)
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
		cache, err := clock.NewCached(t.Context(), time.Millisecond)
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
		if cache, err := clock.NewCached(t.Context(), interval); err == nil || cache != nil {
			t.Fatalf("accepted interval %v", interval)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if cache, err := clock.NewCached(ctx, time.Hour); err != context.Canceled || cache != nil {
		t.Fatalf("canceled constructor returned %v, %v", cache, err)
	}
}
