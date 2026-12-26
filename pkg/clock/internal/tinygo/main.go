// Command tinygo exercises the package in a program TinyGo can build.
// The TinyGo gate runs it because TinyGo cannot compile the test suite.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/yohimik/kit/pkg/clock"
)

func run() error {
	mock := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Unix(100, 0)}})
	var scheduler clock.Schedulerx = mock
	timer := scheduler.NewTimer(time.Second)
	ctx, cancel := scheduler.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	mock.Advance(time.Second)
	select {
	case <-timer.Channel():
	default:
		return errors.New("clock: the mock timer did not fire")
	}
	if ctx.Err() != nil || mock.TimerCount() != 1 {
		return errors.New("clock: the mock deadline ended early")
	}
	mock.Advance(time.Minute)
	if !errors.Is(ctx.Err(), context.DeadlineExceeded) || scheduler.Since(time.Unix(100, 0)) != 61*time.Second {
		return fmt.Errorf("clock: deadline %v after %v", ctx.Err(), scheduler.Since(time.Unix(100, 0)))
	}
	system := clock.NewSystem(clock.SystemOptions{})
	start := system.Now()
	if err := system.Sleep(context.Background(), time.Millisecond); err != nil || system.Since(start) < time.Millisecond {
		return fmt.Errorf("clock: system sleep returned %v after %v", err, system.Since(start))
	}
	cache, err := clock.NewCached(context.Background(), clock.CachedOptions{OverrideSettings: clock.CachedSettings{Interval: time.Millisecond}})
	if err != nil || cache.Now().IsZero() {
		return fmt.Errorf("clock: cached clock failed: %v", err)
	}
	cache.Close()
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("ok")
}
