// Package watchplan resolves a semantic observation into the portable plan
// executed by the Earthwatch Edge Function.
package watchplan

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/oscarhugopaz/earth-cli/internal/geometry"
	"github.com/oscarhugopaz/earth-cli/internal/index"
	"github.com/oscarhugopaz/earth-cli/internal/observation"
	"github.com/oscarhugopaz/earth-cli/internal/provider"
	"github.com/oscarhugopaz/earth-cli/internal/version"
)

// Plan is the JSON contract stored in watch_metrics.plan.
type Plan struct {
	Version              int       `json:"version"`
	Provider             string    `json:"provider"`
	Observation          string    `json:"observation"`
	Index                string    `json:"index,omitempty"`
	Title                string    `json:"title,omitempty"`
	Collection           string    `json:"collection"`
	ProcessingCollection string    `json:"processing_collection"`
	Evalscript           string    `json:"evalscript"`
	OutputID             string    `json:"output_id"`
	Unit                 string    `json:"unit,omitempty"`
	Formula              string    `json:"formula,omitempty"`
	BBox                 []float64 `json:"bbox"`
	Window               string    `json:"window"`
	Interval             string    `json:"interval"`
	ResolutionM          float64   `json:"resolution_m"`
	Percentiles          []string  `json:"percentiles,omitempty"`
	Mask                 string    `json:"mask,omitempty"`
	EstimatedPU          float64   `json:"estimated_pu,omitempty"`
	CreatedWith          string    `json:"created_with,omitempty"`
}

// Request carries the watch-level values needed to resolve one metric.
type Request struct {
	BBox        *geometry.BBox
	Start       *time.Time
	End         *time.Time
	Window      string
	Interval    string
	ResolutionM float64
	Index       string
	Percentiles []int
}

// Build resolves an observation into a plan for the given provider. It does
// not call the observation API; the PU estimate is computed locally.
func Build(p provider.Provider, observationName, providerName string, req Request) (Plan, error) {
	if p == nil {
		return Plan{}, fmt.Errorf("provider is required")
	}
	if p.Name() != "copernicus" {
		return Plan{}, fmt.Errorf("earth watch supports the copernicus provider today, got %q", p.Name())
	}
	if req.BBox == nil {
		return Plan{}, fmt.Errorf("a bbox is required")
	}
	if strings.TrimSpace(req.Window) == "" {
		return Plan{}, fmt.Errorf("a window is required")
	}

	canonical, ok := observation.CanonicalName(observationName)
	if !ok {
		return Plan{}, observation.UnknownError(observationName)
	}
	target, ok := observation.TargetFor(canonical, providerName)
	if !ok {
		return Plan{}, fmt.Errorf("observation %q is not supported by provider %q", canonical, providerName)
	}

	indexName := strings.TrimSpace(target.Index)
	if strings.TrimSpace(req.Index) != "" {
		indexName = strings.TrimSpace(req.Index)
	}

	var (
		evalscript string
		outputID   string
		unit       string
		formula    string
		title      string
		mask       string
	)
	custom := target.Thermal || strings.TrimSpace(target.Evalscript) != ""
	if custom {
		evalscript = target.Evalscript
		outputID = target.OutputID
		unit = target.Unit
		formula = target.Formula
		title = strings.ToUpper(indexName)
		if title == "" {
			title = strings.ToUpper(target.OutputID)
		}
	} else {
		def, ok := index.Lookup(indexName)
		if !ok {
			return Plan{}, index.UnknownError(indexName)
		}
		evalscript = def.Evalscript
		outputID = def.OutputID
		unit = def.Unit
		formula = def.Formula
		title = def.Title
		mask = "SCL"
	}

	if strings.TrimSpace(evalscript) == "" || strings.TrimSpace(outputID) == "" {
		return Plan{}, fmt.Errorf("observation %q did not resolve an evalscript/output id", canonical)
	}

	interval := strings.TrimSpace(req.Interval)
	if interval == "" {
		interval = strings.TrimSpace(target.DefaultInterval)
	}
	if interval == "" {
		interval = "P10D"
	}
	resolution := req.ResolutionM
	if resolution <= 0 {
		resolution = target.DefaultResolutionM
	}
	if resolution <= 0 {
		resolution = 10
	}
	percentiles := req.Percentiles
	if len(percentiles) == 0 {
		percentiles = []int{10, 50, 90}
	}
	percentileStrings := make([]string, 0, len(percentiles))
	for _, percentile := range percentiles {
		percentileStrings = append(percentileStrings, strconv.Itoa(percentile))
	}

	processingCollection := strings.TrimSpace(target.ProcessingCollection)
	if processingCollection == "" {
		processingCollection = target.Collection
	}

	plan := Plan{
		Version:              1,
		Provider:             p.Name(),
		Observation:          canonical,
		Index:                indexName,
		Title:                title,
		Collection:           target.Collection,
		ProcessingCollection: processingCollection,
		Evalscript:           evalscript,
		OutputID:             outputID,
		Unit:                 unit,
		Formula:              formula,
		BBox:                 req.BBox.Slice(),
		Window:               req.Window,
		Interval:             interval,
		ResolutionM:          resolution,
		Percentiles:          percentileStrings,
		Mask:                 mask,
		CreatedWith:          "earth-cli " + versionString(),
	}

	if indexProvider, ok := p.(provider.IndexProvider); ok && indexProvider.SupportsIndex() {
		estimate := indexProvider.PlanIndex(provider.IndexRequest{
			Collection:  processingCollection,
			Index:       indexName,
			BBox:        req.BBox,
			Start:       req.Start,
			End:         req.End,
			Interval:    interval,
			Resolution:  resolution,
			Percentiles: percentiles,
			Evalscript:  evalscript,
			OutputID:    outputID,
			Unit:        unit,
			Title:       title,
			Formula:     formula,
			DryRun:      true,
		})
		plan.EstimatedPU = estimate.EstimatedPU
	}
	return plan, nil
}

func versionString() string {
	value := strings.TrimSpace(version.Version)
	if value == "" || value == "dev" {
		return "dev"
	}
	return value
}
