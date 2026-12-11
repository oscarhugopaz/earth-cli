package watch

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// Snapshot is the local JSON contract shared with the demo viewer.
type Snapshot struct {
	Watch   WatchSnapshot    `json:"watch"`
	Metrics []MetricSnapshot `json:"metrics"`
	Source  string           `json:"source"`
}

// WatchSnapshot is the watch metadata rendered by the viewer.
type WatchSnapshot struct {
	Name       string    `json:"name"`
	Title      string    `json:"title,omitempty"`
	Status     string    `json:"status"`
	Area       string    `json:"area"`
	BBox       []float64 `json:"bbox"`
	Window     string    `json:"window"`
	Every      string    `json:"every"`
	TTL        string    `json:"ttl"`
	Visibility string    `json:"visibility"`
	CreatedAt  time.Time `json:"created_at"`
	ExpiresAt  time.Time `json:"expires_at"`
}

// MetricSnapshot is one observation rendered by the viewer.
type MetricSnapshot struct {
	Observation    string   `json:"observation"`
	Index          string   `json:"index,omitempty"`
	Interval       string   `json:"interval,omitempty"`
	Scenes         int      `json:"scenes"`
	MeanCloudCover *float64 `json:"mean_cloud_cover,omitempty"`
	BestScene      string   `json:"best_scene,omitempty"`
	Series         []Point  `json:"series"`
}

// Point is one aggregation interval. The demo viewer only needs From/To/Mean;
// the extra fields keep the snapshot useful for debugging and future layouts.
type Point struct {
	From    string   `json:"from"`
	To      string   `json:"to"`
	Mean    *float64 `json:"mean"`
	Min     *float64 `json:"min,omitempty"`
	Max     *float64 `json:"max,omitempty"`
	P10     *float64 `json:"p10,omitempty"`
	P50     *float64 `json:"p50,omitempty"`
	P90     *float64 `json:"p90,omitempty"`
	Samples *int     `json:"samples,omitempty"`
}

// PrintSummary writes a compact human-readable result.
func PrintSummary(w io.Writer, snapshot *Snapshot, path string) {
	fmt.Fprintf(w, "watch %s\n", snapshot.Watch.Name)
	fmt.Fprintf(w, "  title     %s\n", snapshot.Watch.Title)
	fmt.Fprintf(w, "  area      %s\n", formatBBox(snapshot.Watch.BBox))
	fmt.Fprintf(w, "  metrics   %s\n", metricNames(snapshot.Metrics))
	fmt.Fprintf(w, "  window    %s · every %s · ttl %s\n", snapshot.Watch.Window, snapshot.Watch.Every, snapshot.Watch.TTL)
	fmt.Fprintf(w, "  expires   %s\n", snapshot.Watch.ExpiresAt.Format("2006-01-02 15:04 UTC"))
	fmt.Fprintf(w, "  output    %s\n", path)
	for _, metric := range snapshot.Metrics {
		if metric.Index == "" {
			fmt.Fprintf(w, "  %-10s  no index computed (check Copernicus credentials)\n", metric.Observation)
			continue
		}
		latest := latestMean(metric.Series)
		fmt.Fprintf(w, "  %-10s  %s %s · %d scenes · %s cloud\n",
			metric.Observation, metric.Index, formatMean(latest), metric.Scenes, formatCloud(metric.MeanCloudCover))
	}
}

func latestMean(series []Point) *float64 {
	for i := len(series) - 1; i >= 0; i-- {
		if series[i].Mean != nil {
			return series[i].Mean
		}
	}
	return nil
}

func formatMean(value *float64) string {
	if value == nil {
		return "—"
	}
	return strconv.FormatFloat(*value, 'f', 3, 64)
}

func formatCloud(value *float64) string {
	if value == nil {
		return "—"
	}
	return strconv.FormatFloat(*value, 'f', 1, 64) + "%"
}

func metricNames(metrics []MetricSnapshot) string {
	names := make([]string, 0, len(metrics))
	for _, metric := range metrics {
		names = append(names, metric.Observation)
	}
	return strings.Join(names, ", ")
}

func formatBBox(bbox []float64) string {
	parts := make([]string, 0, len(bbox))
	for _, value := range bbox {
		parts = append(parts, strconv.FormatFloat(value, 'g', -1, 64))
	}
	return strings.Join(parts, ",")
}
