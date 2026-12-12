package cli

import (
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
