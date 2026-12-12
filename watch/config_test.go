package watch

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfigPath(t *testing.T) {
	lookup := func(values map[string]string) func(string) (string, bool) {
		return func(key string) (string, bool) {
			value, ok := values[key]
			return value, ok
		}
	}

	if got := ConfigPath(lookup(map[string]string{"XDG_CONFIG_HOME": "/tmp/xdg", "HOME": "/home/user"})); got != "/tmp/xdg/earth/watch.yaml" {
		t.Fatalf("xdg path = %q", got)
	}
	if got := ConfigPath(lookup(map[string]string{"HOME": "/home/user"})); got != "/home/user/.config/earth/watch.yaml" {
		t.Fatalf("home path = %q", got)
	}
	if got := ConfigPath(lookup(nil)); got != "" {
		t.Fatalf("empty path = %q", got)
	}
}

func TestSaveLoadConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "earth", "watch.yaml")
	want := Config{Supabase: SupabaseConfig{
		ProjectRef: "abcdefghijklmnopqrst",
		URL:        "https://abcdefghijklmnopqrst.supabase.co",
		AnonKey:    "anon-key",
	}, RunnerSecret: "runner-secret", WebhookSecret: "webhook-secret"}
	if err := SaveConfig(path, want); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o, want 600", info.Mode().Perm())
	}

	got, found, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if !found {
		t.Fatal("config not found")
	}
	if got.Supabase.ProjectRef != want.Supabase.ProjectRef ||
		got.Supabase.URL != want.Supabase.URL ||
		got.Supabase.AnonKey != want.Supabase.AnonKey ||
		got.RunnerSecret != want.RunnerSecret ||
		got.WebhookSecret != want.WebhookSecret {
		t.Fatalf("config = %+v, want %+v", got, want)
	}
}

func TestLoadConfigMissing(t *testing.T) {
	_, found, err := LoadConfig(filepath.Join(t.TempDir(), "missing.yaml"))
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if found {
		t.Fatal("missing config reported as found")
	}
}
