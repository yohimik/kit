//go:build !race

package service_test

import (
	"testing"

	"github.com/yohimik/kit/pkg/logger"
	"github.com/yohimik/kit/pkg/service"
)

const allocationRunCount = 1000

func TestLookupAllocations(t *testing.T) {
	s := service.New(service.Options{Name: "worker"})
	defer s.Stop()
	if got := testing.AllocsPerRun(allocationRunCount, func() {
		service.GetName(s.Context())
		logger.GetLogger(s.Context())
	}); got != 0 {
		t.Fatalf("looking up context values allocated %.2f times", got)
	}
}
