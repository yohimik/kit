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

	signals <- syscall.SIGTERM
	<-s.Soft()
	fmt.Println("stop accepting work")

	signals <- os.Interrupt
	<-s.Hard()
	fmt.Println("cancel pending work")
	// Output:
	// stop accepting work
	// cancel pending work
}
