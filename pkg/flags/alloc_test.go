//go:build !race

package flags

import "testing"

const allocationRunCount = 100

var result map[string]any

func TestParseAllocations(t *testing.T) {
	for _, tc := range []struct {
		args  []string
		limit float64
	}{
		{args: nil, limit: 0},
		{args: []string{"--quiet", "--count=8080", "--log-level=debug"}, limit: 4},
	} {
		got := testing.AllocsPerRun(allocationRunCount, func() {
			var err error
			result, _, err = options.Parse(tc.args)
			if err != nil {
				t.Fatal(err)
			}
		})
		if got > tc.limit {
			t.Errorf("%q: %.0f allocations, budget %.0f", tc.args, got, tc.limit)
		}
	}
}
