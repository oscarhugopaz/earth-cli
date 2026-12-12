package cli

import (
	"encoding/json"
	"testing"
)

func TestHostedWatchRowUnmarshal(t *testing.T) {
	payload := `[{
		"id": "w1",
		"slug": "vineyard",
		"status": "active",
		"visibility": "unlisted",
		"expires_at": "2026-12-26T03:15:00Z",
		"workspaces": {"handle": "earthwatch-test"},
		"watch_metrics": [{"count": 2}]
	}]`
	var rows []hostedWatchRow
	if err := json.Unmarshal([]byte(payload), &rows); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d", len(rows))
	}
	if rows[0].workspaceHandle() != "earthwatch-test" {
		t.Fatalf("workspace = %q", rows[0].workspaceHandle())
	}
	if rows[0].metricCount() != 2 {
		t.Fatalf("metric count = %d", rows[0].metricCount())
	}
}

func TestHostedWatchRowMissingEmbeds(t *testing.T) {
	var row hostedWatchRow
	if row.workspaceHandle() != "" {
		t.Fatalf("workspace = %q", row.workspaceHandle())
	}
	if row.metricCount() != -1 {
		t.Fatalf("metric count = %d", row.metricCount())
	}
}

func TestMetricKey(t *testing.T) {
	if metricKey("vegetation", "ndvi") == metricKey("vegetation", "ndmi") {
		t.Fatal("metric keys collide across indices")
	}
}
