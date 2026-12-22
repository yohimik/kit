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
	s := graceful.NewSubscription(context.Background(), signals)
	defer s.Close()

	stopped := make(chan struct{})
	s.Soft(func() {
		fmt.Println("stop accepting work")
		close(stopped)
	})
	s.Hard(func() { fmt.Println("cancel pending work") })

	signals <- syscall.SIGTERM
	<-stopped
	signals <- os.Interrupt
	s.Wait()
	// Output:
	// stop accepting work
	// cancel pending work
}
