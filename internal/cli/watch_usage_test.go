package cli

import "testing"

func TestRunsPerDay(t *testing.T) {
	cases := map[string]float64{
		"24h": 1,
		"1d":  1,
		"6h":  4,
		"12h": 2,
		"7d":  1.0 / 7.0,
	}
	for cadence, want := range cases {
		if got := runsPerDay(cadence); got != want {
			t.Fatalf("runsPerDay(%q) = %f, want %f", cadence, got, want)
		}
	}
	if got := runsPerDay("nonsense"); got != 1 {
		t.Fatalf("invalid cadence = %f", got)
	}
}
