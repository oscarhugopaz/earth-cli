// Package watch parses Earthwatch watch definitions and carries the embedded
// Supabase blueprint used by `earth watch init`.
package watch

import (
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Watch is the top-level earth.yaml document.
type Watch struct {
	APIVersion string   `yaml:"apiVersion" json:"apiVersion"`
	Kind       string   `yaml:"kind" json:"kind"`
	Metadata   Metadata `yaml:"metadata" json:"metadata"`
	Spec       Spec     `yaml:"spec" json:"spec"`
}

// Metadata identifies the watch.
type Metadata struct {
	Name        string `yaml:"name" json:"name"`
	Title       string `yaml:"title,omitempty" json:"title,omitempty"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
}

// Spec is the actual watch contract.
type Spec struct {
	Area       Area     `yaml:"area" json:"area"`
	Metrics    []Metric `yaml:"metrics" json:"metrics"`
	Window     string   `yaml:"window" json:"window"`
	Every      string   `yaml:"every" json:"every"`
	TTL        string   `yaml:"ttl" json:"ttl"`
	Visibility string   `yaml:"visibility" json:"visibility"`
	Webhook    string   `yaml:"webhook,omitempty" json:"webhook,omitempty"`
	Alert      *Alert   `yaml:"alert,omitempty" json:"alert,omitempty"`
}

// Alert configures a change threshold. The runner includes the change in the
// webhook payload and marks the run as an alert when it is crossed.
type Alert struct {
	ChangePercent float64 `yaml:"change_percent" json:"change_percent"`
}

// Area is the patch of Earth to watch.
type Area struct {
	BBox []float64 `yaml:"bbox" json:"bbox"`
}

// Metric is one observation in a watch.
type Metric struct {
	Observation string  `yaml:"observation" json:"observation"`
	Index       string  `yaml:"index,omitempty" json:"index,omitempty"`
	Resolution  float64 `yaml:"resolution,omitempty" json:"resolution,omitempty"`
	Interval    string  `yaml:"interval,omitempty" json:"interval,omitempty"`
}

var (
	namePattern     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}$`)
	durationPattern = regexp.MustCompile(`^[0-9]+(h|d|w)$`)
)

// Load reads and validates a watch from a YAML file.
func Load(path string) (*Watch, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var watch Watch
	if err := yaml.Unmarshal(data, &watch); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if err := watch.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &watch, nil
}

// Validate enforces the v0 contract.
func (w *Watch) Validate() error {
	if w.APIVersion != "earth/v1" {
		return fmt.Errorf("apiVersion must be earth/v1, got %q", w.APIVersion)
	}
	if w.Kind != "Watch" {
		return fmt.Errorf("kind must be Watch, got %q", w.Kind)
	}
	if !namePattern.MatchString(w.Metadata.Name) {
		return fmt.Errorf("metadata.name must match %s", namePattern)
	}
	if len(w.Spec.Area.BBox) != 4 {
		return fmt.Errorf("spec.area.bbox must have exactly 4 numbers")
	}
	minLon, minLat, maxLon, maxLat := w.Spec.Area.BBox[0], w.Spec.Area.BBox[1], w.Spec.Area.BBox[2], w.Spec.Area.BBox[3]
	if minLon >= maxLon || minLat >= maxLat {
		return fmt.Errorf("spec.area.bbox must be [minLon, minLat, maxLon, maxLat]")
	}
	if minLon < -180 || maxLon > 180 || minLat < -90 || maxLat > 90 {
		return fmt.Errorf("spec.area.bbox is outside WGS84 bounds")
	}
	if len(w.Spec.Metrics) == 0 {
		return fmt.Errorf("spec.metrics must contain at least one observation")
	}
	if len(w.Spec.Metrics) > 3 {
		return fmt.Errorf("spec.metrics supports at most 3 observations")
	}
	seen := map[string]bool{}
	for i, metric := range w.Spec.Metrics {
		if strings.TrimSpace(metric.Observation) == "" {
			return fmt.Errorf("spec.metrics[%d].observation is required", i)
		}
		if metric.Resolution < 0 {
			return fmt.Errorf("spec.metrics[%d].resolution must be positive", i)
		}
		key := metric.Observation + ":" + metric.Index
		if seen[key] {
			return fmt.Errorf("spec.metrics[%d] duplicates %s", i, metric.Observation)
		}
		seen[key] = true
	}
	if !durationPattern.MatchString(w.Spec.Window) {
		return fmt.Errorf("spec.window must be a duration like 90d, 12h or 2w")
	}
	if !durationPattern.MatchString(w.Spec.Every) {
		return fmt.Errorf("spec.every must be a duration like 24h, 1d or 1w")
	}
	if !durationPattern.MatchString(w.Spec.TTL) {
		return fmt.Errorf("spec.ttl must be a duration like 14d, 12h or 2w")
	}
	switch w.Spec.Visibility {
	case "":
		w.Spec.Visibility = "unlisted"
	case "unlisted", "private", "public":
	default:
		return fmt.Errorf("spec.visibility must be unlisted, private or public")
	}
	if strings.TrimSpace(w.Spec.Webhook) != "" {
		parsed, err := url.Parse(strings.TrimSpace(w.Spec.Webhook))
		if err != nil || parsed.Host == "" || parsed.Scheme != "https" {
			return fmt.Errorf("spec.webhook must be an https URL")
		}
		w.Spec.Webhook = parsed.String()
	}
	if w.Spec.Alert != nil {
		if w.Spec.Alert.ChangePercent <= 0 || w.Spec.Alert.ChangePercent > 1000 {
			return fmt.Errorf("spec.alert.change_percent must be between 0 and 1000")
		}
	}
	return nil
}

// ParseDuration parses a watch duration such as 12h, 90d or 2w.
func ParseDuration(raw string) (time.Duration, error) {
	trimmed := strings.TrimSpace(raw)
	if !durationPattern.MatchString(trimmed) {
		return 0, fmt.Errorf("invalid duration %q: use 12h, 90d or 2w", raw)
	}
	amount, err := strconv.Atoi(trimmed[:len(trimmed)-1])
	if err != nil || amount <= 0 {
		return 0, fmt.Errorf("invalid duration %q: use a positive value", raw)
	}
	switch trimmed[len(trimmed)-1] {
	case 'h':
		return time.Duration(amount) * time.Hour, nil
	case 'd':
		return time.Duration(amount) * 24 * time.Hour, nil
	default:
		return time.Duration(amount) * 7 * 24 * time.Hour, nil
	}
}

// BBoxString formats the bbox for display and debugging.
func (w *Watch) BBoxString() string {
	parts := make([]string, 0, len(w.Spec.Area.BBox))
	for _, value := range w.Spec.Area.BBox {
		parts = append(parts, fmt.Sprintf("%g", value))
	}
	return strings.Join(parts, ",")
}
