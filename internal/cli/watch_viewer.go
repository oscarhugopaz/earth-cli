package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/oscarhugopaz/earth-cli/internal/apperr"
	"github.com/oscarhugopaz/earth-cli/watch"
)

func newWatchViewerCommand(env Environment) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "viewer",
		Short: "Build, serve, and open the static watch viewer",
	}
	cmd.AddCommand(newViewerDeployCommand(env), newViewerServeCommand(env), newViewerOpenCommand(env))
	return cmd
}

func newViewerDeployCommand(env Environment) *cobra.Command {
	var (
		target string
		out    string
		handle string
		slug   string
	)
	cmd := &cobra.Command{
		Use:   "deploy",
		Short: "Build a static viewer for your Supabase project",
		Long: `Build a self-contained viewer configured for your Supabase project.

The output is a single index.html. Host it on your own static hosting (Vercel,
Netlify, GitHub Pages, Cloudflare Pages, S3, or any web server). Then point the
workspace at it so share links use your domain:

  earth watch workspace update --viewer-url https://viewer.example.com

Use "earth watch viewer serve" to preview the build locally.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			session, err := newSession(cmd, env)
			if err != nil {
				return err
			}
			cfg, err := loadHostedConfig(env)
			if err != nil {
				return err
			}
			client, authSession, err := hostedClient(cmd, env)
			if err != nil {
				return err
			}
			workspace, err := fetchWorkspace(cmd.Context(), client, authSession.UserID, handle)
			if err != nil {
				return err
			}
			html, err := buildViewerHTML(cfg, workspace, strings.TrimSpace(slug))
			if err != nil {
				return err
			}
			if target != "dir" && target != "export" {
				return apperr.Usage("unknown target %q; the viewer is exported as a static directory", target)
			}
			path := strings.TrimSpace(out)
			if path == "" {
				path = "earthwatch-viewer"
			}
			if err := os.MkdirAll(path, 0o755); err != nil {
				return apperr.Wrap(err, "create viewer directory")
			}
			file := filepath.Join(path, "index.html")
			if err := os.WriteFile(file, html, 0o644); err != nil {
				return apperr.Wrap(err, "write viewer")
			}
			absolute, _ := filepath.Abs(file)
			result := map[string]any{
				"target":    "dir",
				"workspace": workspace.Handle,
				"file":      absolute,
			}
			if session.json {
				return session.printer.JSONValue(result)
			}
			session.printer.Line("✓ viewer written")
			session.printer.Field("workspace", workspace.Handle)
			session.printer.Field("file", absolute)
			session.printer.Line("")
			session.printer.Line("Preview it locally:")
			session.printer.Line("  earth watch viewer serve")
			session.printer.Line("")
			session.printer.Line("Publish it with your static host, for example:")
			session.printer.Line("  npx vercel deploy --prod %s", path)
			session.printer.Line("  npx netlify deploy --prod --dir %s", path)
			session.printer.Line("  # GitHub Pages: copy index.html into your Pages branch or docs/")
			session.printer.Line("")
			session.printer.Line("Then save the public URL:")
			session.printer.Line("  earth watch workspace update --viewer-url https://your-domain")
			return nil
		},
	}
	cmd.Flags().StringVar(&target, "target", "dir", "static export target (dir)")
	cmd.Flags().StringVar(&out, "out", "earthwatch-viewer", "output directory")
	cmd.Flags().StringVar(&handle, "workspace", "", "workspace handle (default: the first owned workspace)")
	cmd.Flags().StringVar(&slug, "watch", "", "default watch slug for the viewer")
	return cmd
}

func newViewerServeCommand(env Environment) *cobra.Command {
	var (
		file string
		addr string
		open bool
	)
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Serve the built viewer locally",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			data, err := os.ReadFile(file)
			if err != nil {
				return apperr.Wrap(err, "read viewer (run `earth watch viewer deploy` first)")
			}
			if strings.TrimSpace(addr) == "" {
				addr = "127.0.0.1:8787"
			}
			server := &http.Server{
				Addr:              addr,
				ReadHeaderTimeout: 5 * time.Second,
				Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					w.Header().Set("Cache-Control", "no-store")
					w.Write(data)
				}),
			}
			errCh := make(chan error, 1)
			go func() {
				if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
					errCh <- err
				}
			}()
			url := "http://" + addr
			fmt.Fprintf(env.Stdout, "serving %s at %s\n", file, url)
			fmt.Fprintln(env.Stdout, "press ctrl+c to stop")
			if open {
				if err := openInBrowser(url); err != nil {
					fmt.Fprintf(env.Stderr, "open browser: %v\n", err)
				}
			}
			select {
			case err := <-errCh:
				return apperr.Wrap(err, "serve viewer")
			case <-cmd.Context().Done():
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				_ = server.Shutdown(ctx)
				return nil
			}
		},
	}
	cmd.Flags().StringVar(&file, "file", filepath.Join("earthwatch-viewer", "index.html"), "viewer HTML file")
	cmd.Flags().StringVar(&addr, "addr", "127.0.0.1:8787", "listen address")
	cmd.Flags().BoolVar(&open, "open", false, "open the viewer in the default browser")
	return cmd
}

func newViewerOpenCommand(env Environment) *cobra.Command {
	var (
		handle string
		slug   string
		open   bool
		file   string
	)
	cmd := &cobra.Command{
		Use:   "open",
		Short: "Print or open the viewer URL",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			session, err := newSession(cmd, env)
			if err != nil {
				return err
			}
			client, authSession, err := hostedClient(cmd, env)
			if err != nil {
				return err
			}
			workspace, err := fetchWorkspace(cmd.Context(), client, authSession.UserID, handle)
			if err != nil {
				return err
			}
			base := deref(workspace.ViewerURL)
			if strings.TrimSpace(base) == "" {
				absolute, absErr := filepath.Abs(file)
				if absErr != nil {
					return apperr.Wrap(absErr, "resolve viewer file")
				}
				if _, statErr := os.Stat(absolute); statErr != nil {
					return apperr.Usage("the workspace has no viewer URL and no local build was found; run `earth watch viewer deploy` or `earth watch viewer serve`")
				}
				base = "file://" + filepath.ToSlash(absolute)
				if runtime.GOOS == "windows" {
					base = "file:///" + filepath.ToSlash(absolute)
				}
			}
			viewerURL := viewerRouteURL(base, workspace.Handle, strings.TrimSpace(slug), "")
			if session.json {
				return session.printer.JSONValue(map[string]any{"url": viewerURL})
			}
			session.printer.Line("%s", viewerURL)
			if open {
				if err := openInBrowser(viewerURL); err != nil {
					return apperr.Wrap(err, "open browser")
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&handle, "workspace", "", "workspace handle (default: the first owned workspace)")
	cmd.Flags().StringVar(&slug, "watch", "", "watch slug to open (default: the portfolio)")
	cmd.Flags().StringVar(&file, "file", filepath.Join("earthwatch-viewer", "index.html"), "local viewer file fallback")
	cmd.Flags().BoolVar(&open, "open", false, "open the URL in the default browser")
	return cmd
}

func buildViewerHTML(cfg watch.Config, workspace hostedWorkspaceRow, slug string) ([]byte, error) {
	template, err := watch.ViewerFS.ReadFile("viewer/index.html")
	if err != nil {
		return nil, apperr.Wrap(err, "read embedded viewer")
	}
	viewerConfig := map[string]any{
		"supabaseUrl":   cfg.Supabase.URL,
		"supabaseKey":   cfg.Supabase.AnonKey,
		"workspace":     workspace.Handle,
		"workspaceName": titleOr(workspace.DisplayName, workspace.Handle),
		"viewerVersion": 1,
	}
	if accent := workspace.themeAccent(); accent != "" {
		viewerConfig["accent"] = accent
		viewerConfig["theme"] = map[string]any{"accent": accent}
	}
	if strings.TrimSpace(slug) != "" {
		viewerConfig["watch"] = strings.TrimSpace(slug)
	}
	encoded, err := json.Marshal(viewerConfig)
	if err != nil {
		return nil, apperr.Wrap(err, "encode viewer config")
	}
	marker := `<script id="earthwatch-config" type="application/json">{}</script>`
	replacement := `<script id="earthwatch-config" type="application/json">` + string(encoded) + `</script>`
	html := strings.Replace(string(template), marker, replacement, 1)
	if html == string(template) {
		return nil, apperr.New("viewer template is missing its config marker")
	}
	title := titleOr(workspace.DisplayName, workspace.Handle)
	html = strings.Replace(html, "<title>Earthwatch</title>", "<title>"+htmlEscape(title)+" · Earthwatch</title>", 1)
	return []byte(html), nil
}

func viewerRouteURL(base, workspaceHandle, slug, token string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if strings.TrimSpace(slug) == "" {
		return base + "#/u/" + url.PathEscape(workspaceHandle)
	}
	route := base + "#/w/" + url.PathEscape(strings.TrimSpace(slug))
	if token != "" {
		route += "?token=" + url.QueryEscape(token)
	}
	return route
}

func htmlEscape(value string) string {
	replacer := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return replacer.Replace(value)
}

func openInBrowser(target string) error {
	var command *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		command = exec.Command("open", target)
	case "windows":
		command = exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	default:
		command = exec.Command("xdg-open", target)
	}
	return command.Start()
}
