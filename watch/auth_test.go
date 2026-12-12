package watch

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAuthPath(t *testing.T) {
	lookup := func(values map[string]string) func(string) (string, bool) {
		return func(key string) (string, bool) {
			value, ok := values[key]
			return value, ok
		}
	}
	if got := AuthPath(lookup(map[string]string{"XDG_CONFIG_HOME": "/tmp/xdg"})); got != "/tmp/xdg/earth/watch-auth.json" {
		t.Fatalf("xdg path = %q", got)
	}
	if got := AuthPath(lookup(map[string]string{"HOME": "/home/user"})); got != "/home/user/.config/earth/watch-auth.json" {
		t.Fatalf("home path = %q", got)
	}
}

func TestSaveLoadClearSession(t *testing.T) {
	path := filepath.Join(t.TempDir(), "earth", "watch-auth.json")
	want := Session{
		AccessToken:  "access",
		RefreshToken: "refresh",
		ExpiresAt:    time.Date(2026, 12, 11, 3, 0, 0, 0, time.UTC),
		UserID:       "user-id",
		Email:        "user@example.com",
	}
	if err := SaveSession(path, want); err != nil {
		t.Fatalf("SaveSession: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o, want 600", info.Mode().Perm())
	}

	got, found, err := LoadSession(path)
	if err != nil {
		t.Fatalf("LoadSession: %v", err)
	}
	if !found {
		t.Fatal("session not found")
	}
	if got.AccessToken != want.AccessToken || got.RefreshToken != want.RefreshToken || got.UserID != want.UserID || got.Email != want.Email {
		t.Fatalf("session = %+v, want %+v", got, want)
	}

	if err := ClearSession(path); err != nil {
		t.Fatalf("ClearSession: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("session still exists: %v", err)
	}
}
