// Command tinygo exercises the package in a program TinyGo can build.
// The TinyGo gate runs it because TinyGo cannot compile the test suite.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"syscall"

	"github.com/yohimik/kit/pkg/graceful"
)

func run() error {
	signals := make(chan os.Signal, 2)
	subscription := graceful.NewSubscription(context.Background(), graceful.Options{Dependencies: graceful.Dependencies{Signals: signals}})
	soft, releaseSoft := graceful.WithSoftShutdown(context.Background(), subscription)
	defer releaseSoft()
	stopped := make(chan struct{})
	escalated := make(chan struct{})
	subscription.RegisterSoftHandler(func() { close(stopped) })
	subscription.RegisterHardHandler(func() { close(escalated) })
	signals <- syscall.SIGTERM
	<-stopped
	<-soft.Done()
	signals <- os.Interrupt
	<-escalated
	subscription.Wait()
	if !errors.Is(context.Cause(soft), graceful.ErrSoftShutdown) {
		return fmt.Errorf("graceful: soft context ended with %v", context.Cause(soft))
	}

	repeats := make(chan os.Signal)
	patient := graceful.NewSubscription(context.Background(), graceful.Options{
		OverrideSettings: graceful.Settings{IsRepeatIgnored: true},
		Dependencies:     graceful.Dependencies{Signals: repeats},
	})
	for range 3 {
		repeats <- os.Interrupt
	}
	select {
	case <-patient.WatchHardShutdown():
		return errors.New("graceful: an ignored repeat escalated")
	case <-patient.Done():
		return errors.New("graceful: an ignored repeat stopped the listener")
	case <-patient.WatchSoftShutdown():
	}
	patient.Close()
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("ok")
}
