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
	sql := buildWatchCronSQL("https://abcdefghijklmnopqrst.supabase.co", secret)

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
		t.Fatalf("secret appears %d times, want 2 (Vault create/update only)", got)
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
		"## 4. Cron and Vault",
		"/tmp/watch.yaml",
	} {
		if !strings.Contains(text, fragment) {
			t.Fatalf("plan is missing %q", fragment)
		}
	}
}
