package watchplan

import (
	"strings"
	"testing"
	"time"

	"github.com/oscarhugopaz/earth-cli/internal/geometry"
	"github.com/oscarhugopaz/earth-cli/internal/providers/copernicus"
)

func testProvider() *copernicus.Provider {
	return copernicus.New("", copernicus.WithCredentials("client-id", "client-secret"))
}

func testRequest() Request {
	bbox := geometry.BBox{MinLon: -70.8, MinLat: -33.6, MaxLon: -70.4, MaxLat: -33.3}
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	return Request{BBox: &bbox, Start: &start, End: &end, Window: "90d"}
}

func TestBuildVegetation(t *testing.T) {
	plan, err := Build(testProvider(), "vegetation", "copernicus", testRequest())
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if plan.Version != 1 || plan.Provider != "copernicus" {
		t.Fatalf("plan header = %+v", plan)
	}
	if plan.Observation != "vegetation" || plan.Index != "ndvi" {
		t.Fatalf("observation/index = %q/%q", plan.Observation, plan.Index)
	}
	if plan.Collection != "sentinel-2-l2a" || plan.ProcessingCollection != "sentinel-2-l2a" {
		t.Fatalf("collections = %q/%q", plan.Collection, plan.ProcessingCollection)
	}
	if plan.OutputID != "ndvi" || !strings.Contains(plan.Evalscript, "ndvi") {
		t.Fatalf("evalscript/output = %q/%q", plan.Evalscript, plan.OutputID)
	}
	if !strings.Contains(plan.Formula, "B08") || plan.Mask != "SCL" {
		t.Fatalf("formula/mask = %q/%q", plan.Formula, plan.Mask)
	}
	if plan.Interval != "P10D" || plan.ResolutionM != 10 {
		t.Fatalf("interval/resolution = %q/%g", plan.Interval, plan.ResolutionM)
	}
	if len(plan.Percentiles) != 3 || plan.Percentiles[1] != "50" {
		t.Fatalf("percentiles = %+v", plan.Percentiles)
	}
	if plan.EstimatedPU <= 0 {
		t.Fatalf("estimated PU = %f", plan.EstimatedPU)
	}
	if !strings.HasPrefix(plan.CreatedWith, "earth-cli ") {
		t.Fatalf("created_with = %q", plan.CreatedWith)
	}
}

func TestBuildTemperature(t *testing.T) {
	req := testRequest()
	req.ResolutionM = 1000
	plan, err := Build(testProvider(), "temperature", "copernicus", req)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if plan.Collection != "sentinel-3-sl-2-lst-ntc" {
		t.Fatalf("collection = %q", plan.Collection)
	}
	if plan.ProcessingCollection != "sentinel-3-slstr-l2" {
		t.Fatalf("processing collection = %q", plan.ProcessingCollection)
	}
	if plan.OutputID != "lst" || plan.Unit != "°C" {
		t.Fatalf("output/unit = %q/%q", plan.OutputID, plan.Unit)
	}
	if plan.Mask != "" {
		t.Fatalf("mask = %q", plan.Mask)
	}
	if plan.ResolutionM != 1000 {
		t.Fatalf("resolution = %g", plan.ResolutionM)
	}
}

func TestBuildRejectsUnknownObservation(t *testing.T) {
	if _, err := Build(testProvider(), "not-a-real-observation", "copernicus", testRequest()); err == nil {
		t.Fatal("expected an unknown observation error")
	}
}

func TestBuildRejectsUnsupportedProvider(t *testing.T) {
	if _, err := Build(testProvider(), "vegetation", "planetary", testRequest()); err == nil {
		t.Fatal("expected an unsupported provider error")
	}
}
