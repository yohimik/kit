//go:build !race

package clock_test

import (
	"testing"
	"time"

	"github.com/yohimik/kit/pkg/clock"
)

const allocationRunCount = 1000

func TestReadAllocations(t *testing.T) {
	cache, err := clock.NewCached(t.Context(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	for _, source := range []clock.Clockx{clock.System{}, cache, clock.NewMock(time.Now())} {
		if got := testing.AllocsPerRun(allocationRunCount, func() { source.Now() }); got != 0 {
			t.Errorf("%T.Now allocated %.2f times per read", source, got)
		}
	}
}
