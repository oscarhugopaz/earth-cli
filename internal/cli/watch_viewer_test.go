package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oscarhugopaz/earth-cli/watch"
)

func TestBuildViewerHTML(t *testing.T) {
	cfg := watch.Config{Supabase: watch.SupabaseConfig{
		URL:     "https://example.supabase.co",
		AnonKey: "anon-key",
	}}
	workspace := hostedWorkspaceRow{
		Handle:      "vineyard",
		DisplayName: "Valle <Colchagua>",
		Theme:       []byte(`{"accent":"#22cc88"}`),
	}
	html, err := buildViewerHTML(cfg, workspace, "demo")
	if err != nil {
		t.Fatalf("buildViewerHTML: %v", err)
	}
	text := string(html)
	for _, fragment := range []string{
		`"supabaseUrl":"https://example.supabase.co"`,
		`"supabaseKey":"anon-key"`,
		`"workspace":"vineyard"`,
		`"watch":"demo"`,
		`"accent":"#22cc88"`,
		`"viewerVersion":1`,
		"<title>Valle &lt;Colchagua&gt; · Earthwatch</title>",
	} {
		if !strings.Contains(text, fragment) {
			t.Fatalf("viewer is missing %q", fragment)
		}
	}
	if strings.Contains(text, `<script id="earthwatch-config" type="application/json">{}</script>`) {
		t.Fatal("viewer config marker was not replaced")
	}
}

func TestViewerRouteURL(t *testing.T) {
	base := "https://example.supabase.co/storage/v1/object/public/earthwatch-viewer/viewer/u/index.html"
	if got := viewerRouteURL(base, "acme", "", ""); got != base+"#/u/acme" {
		t.Fatalf("portfolio URL = %q", got)
	}
	if got := viewerRouteURL(base, "acme", "vineyard", ""); got != base+"#/w/vineyard" {
		t.Fatalf("watch URL = %q", got)
	}
	if got := viewerRouteURL(base, "acme", "vineyard", "abc 123"); got != base+"#/w/vineyard?token=abc+123" {
		t.Fatalf("token URL = %q", got)
	}
}

func TestHTMLEscape(t *testing.T) {
	if got := htmlEscape(`<a href="x">&`); got != `&lt;a href=&quot;x&quot;&gt;&amp;` {
		t.Fatalf("htmlEscape = %q", got)
	}
}

// installFakePlak puts a script named `plak` on PATH. It answers `path` when
// the public directory exists, creates it on `add`, and records `push` calls.
func installFakePlak(t *testing.T, publicDir string) string {
	t.Helper()
	binDir := t.TempDir()
	callsFile := filepath.Join(binDir, "calls.log")
	script := "#!/bin/sh\n" +
		"case \"$1\" in\n" +
		"path)\n" +
		"  if [ -d '" + publicDir + "' ]; then echo '" + publicDir + "'; exit 0; fi\n" +
		"  exit 1;;\n" +
		"add)\n" +
		"  mkdir -p '" + publicDir + "' || exit 1\n" +
		"  exit 0;;\n" +
		"push)\n" +
		"  echo \"$@\" >> '" + callsFile + "'\n" +
		"  exit 0;;\n" +
		"esac\n" +
		"exit 1\n"
	if err := os.WriteFile(filepath.Join(binDir, "plak"), []byte(script), 0o755); err != nil {
		t.Fatalf("write fake plak: %v", err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return callsFile
}

func readCalls(t *testing.T, callsFile string) string {
	t.Helper()
	data, err := os.ReadFile(callsFile)
	if err != nil {
		if os.IsNotExist(err) {
			return ""
		}
		t.Fatalf("read calls: %v", err)
	}
	return string(data)
}

func TestDeployViewerViaPlakHappyPath(t *testing.T) {
	siteDir := filepath.Join(t.TempDir(), "earth.localhost")
	publicDir := filepath.Join(siteDir, "public")
	if err := os.MkdirAll(publicDir, 0o755); err != nil {
		t.Fatalf("mkdir public: %v", err)
	}
	if err := os.WriteFile(filepath.Join(siteDir, ".remote"), []byte("prod\n"), 0o644); err != nil {
		t.Fatalf("write binding: %v", err)
	}
	callsFile := installFakePlak(t, publicDir)

	result, err := deployViewerViaPlak(context.Background(), []byte("<html>viewer</html>"), "earth", "https://earth.example.com/")
	if err != nil {
		t.Fatalf("deployViewerViaPlak: %v", err)
	}
	if result.Site != "earth" || result.Remote != "prod" || result.PublicDir != publicDir {
		t.Fatalf("result = %+v", result)
	}
	if result.URLBase != "https://earth.example.com" {
		t.Fatalf("url base = %q", result.URLBase)
	}
	data, err := os.ReadFile(filepath.Join(publicDir, "index.html"))
	if err != nil {
		t.Fatalf("read viewer: %v", err)
	}
	if string(data) != "<html>viewer</html>" {
		t.Fatalf("viewer = %q", data)
	}
	if calls := readCalls(t, callsFile); !strings.Contains(calls, "push earth --yes") {
		t.Fatalf("plak calls = %q, want a push", calls)
	}
}

func TestDeployViewerViaPlakMissingRemote(t *testing.T) {
	siteDir := filepath.Join(t.TempDir(), "earth.localhost")
	publicDir := filepath.Join(siteDir, "public")
	if err := os.MkdirAll(publicDir, 0o755); err != nil {
		t.Fatalf("mkdir public: %v", err)
	}
	callsFile := installFakePlak(t, publicDir)

	_, err := deployViewerViaPlak(context.Background(), []byte("<html>viewer</html>"), "earth", "")
	if err == nil || !strings.Contains(err.Error(), "plak remote attach") {
		t.Fatalf("error = %v, want attach instructions", err)
	}
	if _, statErr := os.Stat(filepath.Join(publicDir, "index.html")); !os.IsNotExist(statErr) {
		t.Fatalf("index.html should not be written before a remote exists (stat err = %v)", statErr)
	}
	if calls := readCalls(t, callsFile); calls != "" {
		t.Fatalf("plak push must not run without a remote, calls = %q", calls)
	}
}

func TestDeployViewerViaPlakCreatesSiteThenStopsForRemote(t *testing.T) {
	siteDir := filepath.Join(t.TempDir(), "earth.localhost")
	publicDir := filepath.Join(siteDir, "public")
	installFakePlak(t, publicDir)

	_, err := deployViewerViaPlak(context.Background(), []byte("<html>viewer</html>"), "earth", "")
	if err == nil || !strings.Contains(err.Error(), "plak remote attach") {
		t.Fatalf("error = %v, want attach instructions after creation", err)
	}
	if info, statErr := os.Stat(publicDir); statErr != nil || !info.IsDir() {
		t.Fatalf("public dir was not created by plak add: %v", statErr)
	}
}

func TestDeployViewerViaPlakRejectsWordPressSite(t *testing.T) {
	siteDir := filepath.Join(t.TempDir(), "earth.localhost")
	publicDir := filepath.Join(siteDir, "public")
	if err := os.MkdirAll(publicDir, 0o755); err != nil {
		t.Fatalf("mkdir public: %v", err)
	}
	if err := os.WriteFile(filepath.Join(publicDir, "wp-config.php"), []byte("<?php"), 0o644); err != nil {
		t.Fatalf("write wp-config: %v", err)
	}
	if err := os.WriteFile(filepath.Join(siteDir, ".remote"), []byte("prod\n"), 0o644); err != nil {
		t.Fatalf("write binding: %v", err)
	}
	if err := os.WriteFile(filepath.Join(publicDir, "index.html"), []byte("old"), 0o644); err != nil {
		t.Fatalf("write index: %v", err)
	}
	callsFile := installFakePlak(t, publicDir)

	_, err := deployViewerViaPlak(context.Background(), []byte("<html>new</html>"), "earth", "")
	if err == nil || !strings.Contains(err.Error(), "WordPress") {
		t.Fatalf("error = %v, want a WordPress refusal", err)
	}
	data, readErr := os.ReadFile(filepath.Join(publicDir, "index.html"))
	if readErr != nil {
		t.Fatalf("read index: %v", readErr)
	}
	if string(data) != "old" {
		t.Fatalf("WordPress site index was overwritten: %q", data)
	}
	if calls := readCalls(t, callsFile); calls != "" {
		t.Fatalf("plak push must not run for a WordPress site, calls = %q", calls)
	}
}

func TestDeployViewerViaPlakValidation(t *testing.T) {
	if _, err := deployViewerViaPlak(context.Background(), []byte("x"), "Bad_Name", ""); err == nil {
		t.Fatal("expected an invalid site name error")
	}
	if _, err := deployViewerViaPlak(context.Background(), []byte("x"), "earth", "ftp://example.com"); err == nil || !strings.Contains(err.Error(), "http") {
		t.Fatalf("error = %v, want an http(s) URL error", err)
	}
}
