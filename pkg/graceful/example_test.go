package graceful_test

import (
	"context"
	"fmt"
	"os"
	"syscall"

	"github.com/yohimik/kit/pkg/graceful"
)

func ExampleNewSubscription() {
	signals := make(chan os.Signal, 2)
	s := graceful.NewSubscription(context.Background(), graceful.Options{Dependencies: graceful.Dependencies{Signals: signals}})
	defer s.Close()

	stopped := make(chan struct{})
	s.RegisterSoftHandler(func() {
		fmt.Println("stop accepting work")
		close(stopped)
	})
	s.RegisterHardHandler(func() { fmt.Println("cancel pending work") })

	signals <- syscall.SIGTERM
	<-stopped
	signals <- os.Interrupt
	s.Wait()
	// Output:
	// stop accepting work
	// cancel pending work
}
