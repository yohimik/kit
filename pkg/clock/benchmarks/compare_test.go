package benchmarks

import (
	"sync"
	"testing"
	"testing/synctest"
	"time"

	benclock "github.com/benbjohnson/clock"
	"github.com/jonboulle/clockwork"

	"github.com/yohimik/kit/pkg/clock"
)

const refreshInterval = time.Millisecond

type lockedClock struct {
	mu     sync.RWMutex
	sample time.Time
}

func (c *lockedClock) Now() time.Time {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.sample
}

func newLockedClock(tb testing.TB) *lockedClock {
	c := &lockedClock{sample: time.Now()}
	ticker := time.NewTicker(refreshInterval)
	done := make(chan struct{})
	ctx := tb.Context()
	go func() {
		defer close(done)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				c.mu.Lock()
				c.sample = time.Now()
				c.mu.Unlock()
			}
		}
	}()
	tb.Cleanup(func() { <-done })
	return c
}

func newCachedClock(tb testing.TB) clock.Clockx {
	c, err := clock.NewCached(tb.Context(), clock.CachedOptions{OverrideSettings: clock.CachedSettings{Interval: refreshInterval}})
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(c.Close)
	return c
}

type implementation struct {
	name     string
	newClock func(testing.TB) clock.Clockx
}

var epoch = time.Unix(0, 0).UTC()

var groups = []struct {
	name    string
	sources []implementation
	want    func(time.Time) time.Time
}{
	{
		name: "Exact",
		sources: []implementation{
			{"Kit", func(testing.TB) clock.Clockx { return clock.System{} }},
			{"benbjohnson", func(testing.TB) clock.Clockx { return benclock.New() }},
			{"clockwork", func(testing.TB) clock.Clockx { return clockwork.NewRealClock() }},
		},
		want: func(time.Time) time.Time { return time.Now() },
	},
	{
		name: "Cached",
		sources: []implementation{
			{"Kit", newCachedClock},
			{"RWMutex", func(tb testing.TB) clock.Clockx { return newLockedClock(tb) }},
		},
		want: func(start time.Time) time.Time { return start.Add(time.Since(start).Truncate(refreshInterval)) },
	},
	{
		name: "Frozen",
		sources: []implementation{
			{"Kit", func(testing.TB) clock.Clockx {
				return clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: epoch}})
			}},
			{"benbjohnson", func(testing.TB) clock.Clockx { return benclock.NewMock() }},
			{"clockwork", func(testing.TB) clock.Clockx { return clockwork.NewFakeClockAt(epoch) }},
		},
		want: func(time.Time) time.Time { return epoch },
	},
}

func TestEndToEndReadTime(t *testing.T) {
	for _, group := range groups {
		for _, source := range group.sources {
			t.Run(group.name+"/"+source.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					c := source.newClock(t)
					start := time.Now()
					for range 3 {
						synctest.Wait()
						want := group.want(start)
						if got := c.Now(); !got.Equal(want) {
							t.Fatalf("got %v, want %v", got, want)
						}
						time.Sleep(refreshInterval / 2)
					}
				})
			})
		}
	}
}

func BenchmarkNow(b *testing.B) {
	b.Run("Exact/time.Now", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			time.Now()
		}
	})
	for _, group := range groups {
		for _, source := range group.sources {
			b.Run(group.name+"/"+source.name, func(b *testing.B) {
				c := source.newClock(b)
				b.ReportAllocs()
				for b.Loop() {
					c.Now()
				}
			})
		}
	}
}
