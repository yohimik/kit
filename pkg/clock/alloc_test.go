//go:build !race

package clock_test

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/yohimik/kit/pkg/clock"
)

const allocationRunCount = 1000

func TestReadAllocations(t *testing.T) {
	cache, err := clock.NewCached(t.Context(), clock.CachedOptions{OverrideSettings: clock.CachedSettings{Interval: time.Hour}})
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	for _, source := range []clock.Clockx{clock.System{}, cache, clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Now()}})} {
		if got := testing.AllocsPerRun(allocationRunCount, func() { source.Now() }); got != 0 {
			t.Errorf("%T.Now allocated %.2f times per read", source, got)
		}
	}
}

func TestCachedRefreshAllocations(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache, err := clock.NewCached(t.Context(), clock.CachedOptions{OverrideSettings: clock.CachedSettings{Interval: time.Second}})
		if err != nil {
			t.Fatal(err)
		}
		defer cache.Close()
		got := testing.AllocsPerRun(allocationRunCount, func() {
			time.Sleep(time.Second)
			synctest.Wait()
			if sample := cache.Now(); !sample.Equal(time.Now()) {
				t.Fatalf("expired cache returned %v at %v", sample, time.Now())
			}
		})
		if got != 0 {
			t.Fatalf("expired cache allocated %.2f times per refresh", got)
		}
	})
}
