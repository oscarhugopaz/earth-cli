package watch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadVineyardExample(t *testing.T) {
	watch, err := Load("examples/vineyard.yaml")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if watch.Metadata.Name != "vineyard" {
		t.Fatalf("name = %q", watch.Metadata.Name)
	}
	if len(watch.Spec.Metrics) != 2 {
		t.Fatalf("metrics = %d", len(watch.Spec.Metrics))
	}
	if got := watch.BBoxString(); got != "-70.8,-33.6,-70.4,-33.3" {
		t.Fatalf("bbox = %q", got)
	}
}

func TestLoadRejectsInvertedBBox(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.yaml")
	err := os.WriteFile(path, []byte(strings.TrimSpace(`
apiVersion: earth/v1
kind: Watch
metadata:
  name: bad
spec:
  area:
    bbox: [-70.0, -33.0, -71.0, -32.0]
  metrics:
    - observation: vegetation
  window: 30d
  every: 24h
  ttl: 7d
  visibility: unlisted
`)), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected an invalid bbox error")
	}
}

func TestLoadDefaultsVisibility(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ok.yaml")
	err := os.WriteFile(path, []byte(strings.TrimSpace(`
apiVersion: earth/v1
kind: Watch
metadata:
  name: ok
spec:
  area:
    bbox: [-70.8, -33.6, -70.4, -33.3]
  metrics:
    - observation: vegetation
  window: 30d
  every: 24h
  ttl: 7d
`)), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	watch, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if watch.Spec.Visibility != "unlisted" {
		t.Fatalf("visibility = %q", watch.Spec.Visibility)
	}
}

func TestParseDuration(t *testing.T) {
	cases := map[string]int64{
		"12h": 12 * 60 * 60,
		"90d": 90 * 24 * 60 * 60,
		"2w":  14 * 24 * 60 * 60,
	}
	for raw, want := range cases {
		got, err := ParseDuration(raw)
		if err != nil {
			t.Fatalf("ParseDuration(%q): %v", raw, err)
		}
		if int64(got.Seconds()) != want {
			t.Fatalf("ParseDuration(%q) = %s, want %ds", raw, got, want)
		}
	}
	if _, err := ParseDuration("90 days"); err == nil {
		t.Fatal("expected an invalid duration error")
	}
}

func TestLoadWebhookAndAlert(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hooks.yaml")
	err := os.WriteFile(path, []byte(strings.TrimSpace(`
apiVersion: earth/v1
kind: Watch
metadata:
  name: hooks
spec:
  area:
    bbox: [-70.8, -33.6, -70.4, -33.3]
  metrics:
    - observation: vegetation
  window: 30d
  every: 24h
  ttl: 7d
  webhook: https://hooks.example.com/earthwatch
  alert:
    change_percent: 15
`)), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	watch, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if watch.Spec.Webhook != "https://hooks.example.com/earthwatch" {
		t.Fatalf("webhook = %q", watch.Spec.Webhook)
	}
	if watch.Spec.Alert == nil || watch.Spec.Alert.ChangePercent != 15 {
		t.Fatalf("alert = %+v", watch.Spec.Alert)
	}
}

func TestLoadRejectsInsecureWebhook(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hooks.yaml")
	err := os.WriteFile(path, []byte(strings.TrimSpace(`
apiVersion: earth/v1
kind: Watch
metadata:
  name: hooks
spec:
  area:
    bbox: [-70.8, -33.6, -70.4, -33.3]
  metrics:
    - observation: vegetation
  window: 30d
  every: 24h
  ttl: 7d
  webhook: http://hooks.example.com/earthwatch
`)), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected an insecure webhook error")
	}
}

func TestLoadRejectsInvalidAlert(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hooks.yaml")
	err := os.WriteFile(path, []byte(strings.TrimSpace(`
apiVersion: earth/v1
kind: Watch
metadata:
  name: hooks
spec:
  area:
    bbox: [-70.8, -33.6, -70.4, -33.3]
  metrics:
    - observation: vegetation
  window: 30d
  every: 24h
  ttl: 7d
  alert:
    change_percent: -1
`)), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected an invalid alert error")
	}
}
