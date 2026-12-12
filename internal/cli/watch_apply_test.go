package cli

import (
	"testing"

	"github.com/oscarhugopaz/earth-cli/watch"
)

func TestWatchHookBody(t *testing.T) {
	spec := &watch.Watch{}
	spec.Spec.Webhook = "https://hooks.example.com/earthwatch"
	spec.Spec.Alert = &watch.Alert{ChangePercent: 15}
	body, ok := watchHookBody(spec)
	if !ok {
		t.Fatal("expected a hook")
	}
	if body["webhook_url"] != "https://hooks.example.com/earthwatch" {
		t.Fatalf("webhook = %v", body["webhook_url"])
	}
	if body["alert_change_percent"] != 15.0 {
		t.Fatalf("alert = %v", body["alert_change_percent"])
	}
}

func TestWatchHookBodyDisabled(t *testing.T) {
	if _, ok := watchHookBody(&watch.Watch{}); ok {
		t.Fatal("expected no hook")
	}
}
