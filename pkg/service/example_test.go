package service_test

import (
	"context"
	"fmt"
	"time"

	"github.com/yohimik/kit/pkg/clock"
	"github.com/yohimik/kit/pkg/service"
)

type scheduler struct{ *service.Service }

func (s scheduler) nextRun() time.Time { return s.Clock().Now().Add(time.Hour) }

func ExampleNewWithContext() {
	source := clock.NewMock(time.Unix(0, 0).UTC())
	s := scheduler{service.NewWithContext(context.Background(), "daily", service.Options{Clock: source})}
	defer s.Stop()
	fmt.Println(service.GetName(s.Context()), s.nextRun().Format(time.Kitchen))
	s.Stop()
	fmt.Println(s.Context().Err())
	// Output:
	// daily 1:00AM
	// context canceled
}
