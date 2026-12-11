package cli

import (
	"testing"
	"time"

	"github.com/oscarhugopaz/earth-cli/internal/observation"
	"github.com/oscarhugopaz/earth-cli/internal/provider"
)

func TestMetricSnapshot(t *testing.T) {
	mean, min, max := 0.32, 0.10, 0.90
	samples := 1234
	cloud := 12.5
	from := time.Date(2026, 9, 11, 23, 0, 0, 0, time.UTC)
	to := time.Date(2026, 9, 21, 23, 0, 0, 0, time.UTC)
	best := time.Date(2026, 11, 13, 14, 0, 0, 0, time.UTC)

	result := &observation.Result{
		Observation:    "vegetation",
		Scenes:         5,
		MeanCloudCover: &cloud,
		BestScene:      &observation.Scene{DateTime: &best},
		Index: &provider.IndexSeries{
			Title:    "NDVI",
			Interval: "P10D",
			Intervals: []provider.IndexInterval{{
				From:        from,
				To:          to,
				Mean:        &mean,
				Min:         &min,
				Max:         &max,
				SampleCount: &samples,
				Percentiles: map[string]float64{"10.0": 0.1, "50.0": 0.3, "90.0": 0.5},
			}},
		},
	}

	snapshot := metricSnapshot(result)
	if snapshot.Observation != "vegetation" || snapshot.Index != "NDVI" {
		t.Fatalf("unexpected snapshot: %+v", snapshot)
	}
	if snapshot.BestScene != "2026-11-13" {
		t.Fatalf("best scene = %q", snapshot.BestScene)
	}
	if len(snapshot.Series) != 1 {
		t.Fatalf("series = %d", len(snapshot.Series))
	}
	point := snapshot.Series[0]
	if point.From != "2026-09-11" || point.To != "2026-09-21" {
		t.Fatalf("interval dates = %q -> %q", point.From, point.To)
	}
	if point.P10 == nil || *point.P10 != 0.1 {
		t.Fatalf("p10 = %v", point.P10)
	}
	if point.Samples == nil || *point.Samples != samples {
		t.Fatalf("samples = %v", point.Samples)
	}
}
