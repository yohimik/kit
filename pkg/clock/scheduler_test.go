package clock_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yohimik/kit/pkg/clock"
)

var (
	_ clock.Schedulerx = clock.System{}
	_ clock.Schedulerx = (*clock.Mock)(nil)
	_ clock.Schedulerx = (*clock.Cached)(nil)
)

func receive(t *testing.T, channel <-chan time.Time) (time.Time, bool) {
	t.Helper()
	select {
	case stamp := <-channel:
		return stamp, true
	default:
		return time.Time{}, false
	}
}

func TestEndToEndMockTimers(t *testing.T) {
	start := time.Date(2028, time.February, 28, 12, 0, 0, 0, time.UTC)
	mock := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: start}})
	timer := mock.NewTimer(time.Minute)
	if mock.TimerCount() != 1 {
		t.Fatalf("pending timers = %d", mock.TimerCount())
	}
	mock.Advance(time.Minute - time.Nanosecond)
	if _, isFired := receive(t, timer.Channel()); isFired {
		t.Fatal("timer fired before its deadline")
	}
	mock.Advance(time.Hour)
	if stamp, isFired := receive(t, timer.Channel()); !isFired || !stamp.Equal(start.Add(time.Minute)) {
		t.Fatalf("timer delivered %v, %v", stamp, isFired)
	}
	if timer.Stop() || mock.TimerCount() != 0 {
		t.Fatal("a fired timer stayed pending")
	}
	if timer.Reset(time.Second) {
		t.Fatal("resetting a fired timer reported it pending")
	}
	if !timer.Reset(2*time.Second) || !timer.Stop() {
		t.Fatal("a pending timer was not reported")
	}
	mock.Advance(time.Minute)
	if _, isFired := receive(t, timer.Channel()); isFired {
		t.Fatal("a stopped timer fired")
	}
	timer.Reset(time.Second)
	mock.Set(mock.Now().Add(time.Second))
	timer.Reset(time.Hour)
	if _, isFired := receive(t, timer.Channel()); isFired {
		t.Fatal("reset kept the value of the earlier schedule")
	}
	timer.Stop()
	if _, isFired := receive(t, mock.NewTimer(0).Channel()); !isFired {
		t.Fatal("a timer without an interval did not fire at once")
	}
	if mock.Since(start) != mock.Now().Sub(start) || mock.Until(start) != -mock.Since(start) {
		t.Fatal("elapsed time ignores the mock")
	}
}

func TestEndToEndMockCallbackOrder(t *testing.T) {
	var mock clock.Mock
	var order []time.Duration
	record := func() { order = append(order, mock.Since(time.Time{})) }
	mock.AfterFunc(3*time.Second, record)
	mock.AfterFunc(time.Second, record)
	stopped := mock.AfterFunc(2*time.Second, record)
	if stopped.Channel() != nil || !stopped.Stop() {
		t.Fatal("callback timer exposes a channel or was not pending")
	}
	mock.AfterFunc(0, record)
	mock.Advance(time.Minute)
	want := []time.Duration{0, time.Second, 3 * time.Second}
	if len(order) != len(want) || order[1] != want[1] || order[2] != want[2] {
		t.Fatalf("callbacks saw %v, want %v", order, want)
	}
	mock.Advance(-time.Hour)
	if len(order) != len(want) || mock.TimerCount() != 0 {
		t.Fatal("rewinding fired a timer")
	}
}

func TestEndToEndMockTicker(t *testing.T) {
	var mock clock.Mock
	ticker := mock.NewTicker(time.Second)
	mock.Advance(3500 * time.Millisecond)
	if stamp, isFired := receive(t, ticker.Channel()); !isFired || stamp.Sub(time.Time{}) != time.Second {
		t.Fatalf("first tick %v, %v", stamp, isFired)
	}
	if _, isFired := receive(t, ticker.Channel()); isFired {
		t.Fatal("ticks for a slow receiver were queued")
	}
	mock.Advance(500 * time.Millisecond)
	if stamp, isFired := receive(t, ticker.Channel()); !isFired || stamp.Sub(time.Time{}) != 4*time.Second {
		t.Fatalf("next tick %v, %v", stamp, isFired)
	}
	ticker.Reset(time.Minute)
	mock.Advance(59 * time.Second)
	if _, isFired := receive(t, ticker.Channel()); isFired {
		t.Fatal("reset kept the old interval")
	}
	mock.Advance(time.Second)
	if _, isFired := receive(t, ticker.Channel()); !isFired {
		t.Fatal("reset ticker did not tick")
	}
	ticker.Stop()
	mock.Advance(time.Hour)
	if _, isFired := receive(t, ticker.Channel()); isFired || mock.TimerCount() != 0 {
		t.Fatal("a stopped ticker ticked")
	}
	for _, start := range []func(){
		func() { mock.NewTicker(0) },
		func() { ticker.Reset(-time.Second) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("a nonpositive interval was accepted")
				}
			}()
			start()
		}()
	}
}

func TestEndToEndMockSleep(t *testing.T) {
	var mock clock.Mock
	var scheduler clock.Schedulerx = &mock
	result := make(chan error, 1)
	go func() { result <- scheduler.Sleep(t.Context(), time.Minute) }()
	if err := mock.AwaitTimers(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	mock.Advance(time.Minute)
	if err := <-result; err != nil {
		t.Fatalf("sleep returned %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	go func() { result <- scheduler.Sleep(ctx, time.Minute) }()
	if err := mock.AwaitTimers(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := <-result; !errors.Is(err, context.Canceled) || mock.TimerCount() != 0 {
		t.Fatalf("canceled sleep returned %v with %d timers", err, mock.TimerCount())
	}
	if err := scheduler.Sleep(ctx, time.Minute); !errors.Is(err, context.Canceled) {
		t.Fatalf("sleep ignored a canceled context: %v", err)
	}
	if err := scheduler.Sleep(t.Context(), 0); err != nil || mock.TimerCount() != 0 {
		t.Fatalf("empty sleep returned %v", err)
	}
	if err := mock.AwaitTimers(ctx, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("waiting for timers ignored cancellation: %v", err)
	}
}

func TestEndToEndMockDeadline(t *testing.T) {
	start := time.Date(2028, time.February, 28, 12, 0, 0, 0, time.UTC)
	mock := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: start}})
	ctx, cancel := mock.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	child, cancelChild := context.WithCancel(ctx)
	defer cancelChild()
	if deadline, isSet := ctx.Deadline(); !isSet || !deadline.Equal(start.Add(time.Minute)) || ctx.Err() != nil {
		t.Fatalf("deadline %v, %v, %v", deadline, isSet, ctx.Err())
	}
	mock.Advance(time.Minute)
	<-ctx.Done()
	<-child.Done()
	for _, expired := range []context.Context{ctx, child} {
		if !errors.Is(expired.Err(), context.DeadlineExceeded) || !errors.Is(context.Cause(expired), context.DeadlineExceeded) {
			t.Fatalf("expired with %v, cause %v", expired.Err(), context.Cause(expired))
		}
	}
	if mock.TimerCount() != 0 {
		t.Fatal("an expired deadline stayed pending")
	}

	canceled, cancelNow := mock.WithDeadline(t.Context(), mock.Now().Add(time.Hour))
	cancelNow()
	cancelNow()
	if !errors.Is(canceled.Err(), context.Canceled) || mock.TimerCount() != 0 {
		t.Fatalf("canceled with %v and %d timers", canceled.Err(), mock.TimerCount())
	}
	past, cancelPast := mock.WithDeadline(t.Context(), start)
	defer cancelPast()
	if !errors.Is(past.Err(), context.DeadlineExceeded) {
		t.Fatalf("a past deadline returned %v", past.Err())
	}
}

func TestEndToEndDeadlineCause(t *testing.T) {
	slow := errors.New("the upstream took too long")
	mock := clock.NewMock(clock.MockOptions{})
	cache, err := clock.NewCached(t.Context(), clock.CachedOptions{OverrideSettings: clock.CachedSettings{Interval: time.Millisecond}})
	if err != nil {
		t.Fatal(err)
	}
	for name, scheduler := range map[string]clock.Schedulerx{"system": clock.System{}, "cached": cache, "mock": mock} {
		t.Run(name, func(t *testing.T) {
			timed, cancelTimed := scheduler.WithTimeoutCause(t.Context(), time.Millisecond, slow)
			defer cancelTimed()
			dated, cancelDated := scheduler.WithDeadlineCause(t.Context(), scheduler.Now().Add(time.Millisecond), slow)
			defer cancelDated()
			plain, cancelPlain := scheduler.WithTimeoutCause(t.Context(), time.Millisecond, nil)
			defer cancelPlain()
			fired := scheduler.After(time.Millisecond)
			mock.Advance(time.Millisecond)
			<-fired
			for _, expired := range []context.Context{timed, dated} {
				<-expired.Done()
				if !errors.Is(expired.Err(), context.DeadlineExceeded) || !errors.Is(context.Cause(expired), slow) {
					t.Fatalf("expired with %v, cause %v", expired.Err(), context.Cause(expired))
				}
			}
			<-plain.Done()
			if !errors.Is(context.Cause(plain), context.DeadlineExceeded) {
				t.Fatalf("a nil cause became %v", context.Cause(plain))
			}
			early, cancelEarly := scheduler.WithTimeoutCause(t.Context(), time.Hour, slow)
			cancelEarly()
			if !errors.Is(early.Err(), context.Canceled) || errors.Is(context.Cause(early), slow) {
				t.Fatalf("cancellation ended with %v, cause %v", early.Err(), context.Cause(early))
			}
		})
	}
	stopped := errors.New("the parent stopped")
	parent, stop := context.WithCancelCause(t.Context())
	child, cancel := mock.WithTimeoutCause(parent, time.Hour, slow)
	defer cancel()
	stop(stopped)
	<-child.Done()
	if !errors.Is(context.Cause(child), stopped) {
		t.Fatalf("the parent's cause was replaced by %v", context.Cause(child))
	}
}

func TestEndToEndMockDeadlineFollowsParent(t *testing.T) {
	var mock clock.Mock
	parent, cancelParent := context.WithCancel(t.Context())
	ctx, cancel := mock.WithTimeout(parent, time.Hour)
	defer cancel()
	cancelParent()
	<-ctx.Done()
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatalf("parent cancellation returned %v", ctx.Err())
	}
	late, cancelLate := mock.WithTimeout(parent, time.Hour)
	defer cancelLate()
	<-late.Done()
	if !errors.Is(late.Err(), context.Canceled) || mock.TimerCount() != 0 {
		t.Fatalf("canceled parent left %v and %d timers", late.Err(), mock.TimerCount())
	}

	earlier, cancelEarlier := context.WithDeadline(t.Context(), time.Time{}.Add(time.Minute))
	defer cancelEarlier()
	nested, cancelNested := mock.WithDeadline(earlier, time.Time{}.Add(time.Hour))
	defer cancelNested()
	if deadline, _ := nested.Deadline(); !deadline.Equal(time.Time{}.Add(time.Minute)) {
		t.Fatalf("nested deadline %v hides the parent's", deadline)
	}
}

func TestEndToEndConcurrentMockTimers(t *testing.T) {
	const workers, rounds = 8, 200
	var mock clock.Mock
	var group sync.WaitGroup
	for range workers {
		group.Go(func() {
			for range rounds {
				timer := mock.NewTimer(time.Millisecond)
				ctx, cancel := mock.WithTimeout(t.Context(), time.Millisecond)
				mock.Advance(time.Millisecond)
				timer.Stop()
				cancel()
				<-ctx.Done()
			}
		})
	}
	group.Wait()
	if mock.TimerCount() != 0 {
		t.Fatalf("%d timers leaked", mock.TimerCount())
	}
}

func TestEndToEndSystemScheduler(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		cache, err := clock.NewCached(ctx, clock.CachedOptions{OverrideSettings: clock.CachedSettings{Interval: time.Second}})
		if err != nil {
			t.Fatal(err)
		}
		defer cache.Close()
		for _, scheduler := range []clock.Schedulerx{clock.System{}, cache} {
			start := scheduler.Now()
			if err := scheduler.Sleep(ctx, 2*time.Second); err != nil {
				t.Fatal(err)
			}
			if scheduler.Since(start) != 2*time.Second || scheduler.Until(start) != -2*time.Second {
				t.Fatalf("slept %v", scheduler.Since(start))
			}
			timer := scheduler.NewTimer(time.Second)
			ticker := scheduler.NewTicker(time.Second)
			<-timer.Channel()
			<-ticker.Channel()
			ticker.Reset(time.Minute)
			ticker.Stop()
			if timer.Stop() || timer.Reset(time.Hour) || !timer.Stop() {
				t.Fatal("system timer state is inconsistent")
			}
			called := make(chan struct{})
			if scheduler.AfterFunc(time.Second, func() { close(called) }).Channel() != nil {
				t.Fatal("callback timer exposes a channel")
			}
			<-called
			expiring, cancel := scheduler.WithTimeout(ctx, time.Second)
			<-expiring.Done()
			cancel()
			dated, cancelDated := scheduler.WithDeadline(ctx, time.Now().Add(time.Second))
			<-dated.Done()
			cancelDated()
			if !errors.Is(expiring.Err(), context.DeadlineExceeded) || !errors.Is(dated.Err(), context.DeadlineExceeded) {
				t.Fatalf("deadlines ended with %v and %v", expiring.Err(), dated.Err())
			}
			stopped, stop := context.WithCancel(ctx)
			stop()
			if err := scheduler.Sleep(stopped, time.Hour); !errors.Is(err, context.Canceled) {
				t.Fatalf("sleep ignored cancellation: %v", err)
			}
		}
	})
}

func poll(ctx context.Context, source clock.Schedulerx, check func() bool) error {
	ctx, cancel := source.WithTimeout(ctx, time.Minute)
	defer cancel()
	for !check() {
		if err := source.Sleep(ctx, time.Second); err != nil {
			return err
		}
	}
	return nil
}

func TestEndToEndPollTimeout(t *testing.T) {
	source := clock.NewMock(clock.MockOptions{})
	result := make(chan error, 1)
	go func() { result <- poll(t.Context(), source, func() bool { return false }) }()
	if err := source.AwaitTimers(t.Context(), 2); err != nil {
		t.Fatal(err)
	}
	source.Advance(time.Minute)
	if err := <-result; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("poll returned %v", err)
	}
}
