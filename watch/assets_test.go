package watch

import (
	"strings"
	"testing"
)

func TestEmbeddedBlueprint(t *testing.T) {
	migration, err := SupabaseFS.ReadFile("supabase/migrations/20261210000100_init.sql")
	if err != nil {
		t.Fatalf("migration: %v", err)
	}
	for _, fragment := range []string{
		"create table public.watches",
		"earthwatch_claim_due_watches",
		"earthwatch_get_watch_by_share_token",
	} {
		if !strings.Contains(string(migration), fragment) {
			t.Fatalf("migration is missing %q", fragment)
		}
	}

	function, err := SupabaseFS.ReadFile("supabase/functions/run-watches/index.ts")
	if err != nil {
		t.Fatalf("edge function: %v", err)
	}
	for _, fragment := range []string{
		"earthwatch_claim_due_watches",
		"buildStatisticsRequest",
		"normalizeStatistics",
	} {
		if !strings.Contains(string(function), fragment) {
			t.Fatalf("edge function is missing %q", fragment)
		}
	}

	watchSchema, err := SchemaFS.ReadFile("schema/earth.schema.json")
	if err != nil {
		t.Fatalf("watch schema: %v", err)
	}
	if !strings.Contains(string(watchSchema), `"const": "earth/v1"`) {
		t.Fatal("watch schema is missing the earth/v1 apiVersion")
	}

	plan, err := SchemaFS.ReadFile("schema/plan.schema.json")
	if err != nil {
		t.Fatalf("plan schema: %v", err)
	}
	if !strings.Contains(string(plan), "Earthwatch resolved plan") {
		t.Fatal("plan schema looks wrong")
	}

	example, err := ExamplesFS.ReadFile("examples/plan.ndvi.json")
	if err != nil {
		t.Fatalf("plan example: %v", err)
	}
	if !strings.Contains(string(example), "sentinel-2-l2a") {
		t.Fatal("plan example looks wrong")
	}
}
