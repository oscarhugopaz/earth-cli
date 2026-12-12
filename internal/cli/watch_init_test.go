package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildWatchCronSQL(t *testing.T) {
	secret := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	webhookSecret := "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"
	sql := buildWatchCronSQL("https://abcdefghijklmnopqrst.supabase.co", secret, webhookSecret)

	for _, fragment := range []string{
		"earthwatch-run",
		"earthwatch-expire",
		"earthwatch-purge",
		"vault.create_secret",
		"vault.update_secret",
		"decrypted_secret",
		"https://abcdefghijklmnopqrst.supabase.co/functions/v1/run-watches",
		"cron.unschedule('earthwatch-run')",
	} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("cron SQL is missing %q", fragment)
		}
	}
	if got := strings.Count(sql, secret); got != 2 {
		t.Fatalf("runner secret appears %d times, want 2 (Vault create/update only)", got)
	}
	if got := strings.Count(sql, webhookSecret); got != 2 {
		t.Fatalf("webhook secret appears %d times, want 2 (Vault create/update only)", got)
	}
	if !strings.Contains(sql, "earthwatch_webhook_secret") {
		t.Fatal("cron SQL is missing the webhook secret")
	}
}

func TestBuildWatchCronOnlySQL(t *testing.T) {
	sql := buildWatchCronOnlySQL("https://abcdefghijklmnopqrst.supabase.co")
	for _, fragment := range []string{
		"earthwatch-run",
		"earthwatch-expire",
		"earthwatch-purge",
		"decrypted_secret",
		"https://abcdefghijklmnopqrst.supabase.co/functions/v1/run-watches",
		"timeout_milliseconds := 120000",
	} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("cron-only SQL is missing %q", fragment)
		}
	}
	if strings.Contains(sql, "vault.create_secret") || strings.Contains(sql, "vault.update_secret") {
		t.Fatal("cron-only SQL must not touch the Vault secret")
	}
}

func TestQuoteLiteral(t *testing.T) {
	if got := quoteLiteral("O'Reilly"); got != "'O''Reilly'" {
		t.Fatalf("quoteLiteral = %q", got)
	}
}

func TestRedact(t *testing.T) {
	got := redact("id=one secret=two runner=three", "two", "three")
	if got != "id=one secret=*** runner=***" {
		t.Fatalf("redact = %q", got)
	}
}

func TestDecodeJSONWithTargetPrefix(t *testing.T) {
	raw := "Target: project earth\n{\"rows\":[{\"has_watches\":true}]}\n"
	var result struct {
		Rows []struct {
			HasWatches bool `json:"has_watches"`
		} `json:"rows"`
	}
	if err := decodeJSON(raw, &result); err != nil {
		t.Fatalf("decodeJSON: %v", err)
	}
	if len(result.Rows) != 1 || !result.Rows[0].HasWatches {
		t.Fatalf("result = %+v", result)
	}
}

func TestExtractSupabaseAssets(t *testing.T) {
	dir, err := extractSupabaseAssets()
	if err != nil {
		t.Fatalf("extractSupabaseAssets: %v", err)
	}
	defer os.RemoveAll(dir)

	for _, path := range []string{
		"supabase/config.toml",
		"supabase/migrations/20261210000100_init.sql",
		"supabase/functions/run-watches/index.ts",
		"supabase/functions/run-watches/lib.ts",
	} {
		if _, err := os.Stat(filepath.Join(dir, path)); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
}

func TestPrintWatchInitPlan(t *testing.T) {
	var out bytes.Buffer
	env := Environment{Stdout: &out}
	if err := printWatchInitPlan(env, "abcdefghijklmnopqrst", "/tmp/watch.yaml"); err != nil {
		t.Fatalf("printWatchInitPlan: %v", err)
	}
	text := out.String()
	for _, fragment := range []string{
		"## 1. Schema",
		"## 2. Edge Function",
		"## 3. Secrets",
		"EARTHWATCH_RUNNER_SECRET=<generated-runner-secret>",
		"EARTHWATCH_WEBHOOK_SECRET=<generated-webhook-secret>",
		"## 4. Cron and Vault",
		"/tmp/watch.yaml",
	} {
		if !strings.Contains(text, fragment) {
			t.Fatalf("plan is missing %q", fragment)
		}
	}
}

func TestWatchMigrations(t *testing.T) {
	migrations, err := watchMigrations()
	if err != nil {
		t.Fatalf("watchMigrations: %v", err)
	}
	if len(migrations) < 2 {
		t.Fatalf("migrations = %d, want at least 2", len(migrations))
	}
	if migrations[0].Name != baseMigrationName {
		t.Fatalf("first migration = %q", migrations[0].Name)
	}
	for i := 1; i < len(migrations); i++ {
		if migrations[i-1].Name >= migrations[i].Name {
			t.Fatalf("migrations are not sorted: %q >= %q", migrations[i-1].Name, migrations[i].Name)
		}
	}
}

func TestPendingWatchMigrations(t *testing.T) {
	pending, err := pendingWatchMigrations([]string{baseMigrationName})
	if err != nil {
		t.Fatalf("pendingWatchMigrations: %v", err)
	}
	for _, migration := range pending {
		if migration.Name == baseMigrationName {
			t.Fatal("baseline migration should be skipped")
		}
	}
	all, err := watchMigrations()
	if err != nil {
		t.Fatalf("watchMigrations: %v", err)
	}
	if len(pending) != len(all)-1 {
		t.Fatalf("pending = %d, want %d", len(pending), len(all)-1)
	}
}
