package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/oscarhugopaz/earth-cli/internal/apperr"
	"github.com/oscarhugopaz/earth-cli/internal/supabase"
)

type hostedWorkspaceRow struct {
	ID           string          `json:"id"`
	Handle       string          `json:"handle"`
	DisplayName  string          `json:"display_name"`
	DefaultView  string          `json:"default_view"`
	Theme        json.RawMessage `json:"theme"`
	CustomDomain *string         `json:"custom_domain"`
	ViewerURL    *string         `json:"viewer_url"`
}

var workspaceHandlePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,30}$`)

func (w hostedWorkspaceRow) themeAccent() string {
	if len(w.Theme) == 0 {
		return ""
	}
	var theme map[string]any
	if err := json.Unmarshal(w.Theme, &theme); err != nil {
		return ""
	}
	value, _ := theme["accent"].(string)
	return value
}

func fetchWorkspaces(ctx context.Context, client *supabase.Client, userID string) ([]hostedWorkspaceRow, error) {
	data, err := client.REST(ctx, http.MethodGet,
		"/rest/v1/workspaces?owner_id=eq."+url.QueryEscape(userID)+
			"&select=id,handle,display_name,default_view,theme,custom_domain,viewer_url&order=created_at.asc", nil, "")
	if err != nil {
		return nil, workspaceSchemaError(apperr.Wrap(err, "read Supabase workspaces"))
	}
	var rows []hostedWorkspaceRow
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, apperr.Wrap(err, "parse Supabase workspaces")
	}
	return rows, nil
}

func fetchWorkspace(ctx context.Context, client *supabase.Client, userID, handle string) (hostedWorkspaceRow, error) {
	path := "/rest/v1/workspaces?owner_id=eq." + url.QueryEscape(userID) +
		"&select=id,handle,display_name,default_view,theme,custom_domain,viewer_url&order=created_at.asc"
	if strings.TrimSpace(handle) != "" {
		path += "&handle=eq." + url.QueryEscape(strings.TrimSpace(handle))
	}
	path += "&limit=1"
	data, err := client.REST(ctx, http.MethodGet, path, nil, "")
	if err != nil {
		return hostedWorkspaceRow{}, workspaceSchemaError(apperr.Wrap(err, "read Supabase workspace"))
	}
	var rows []hostedWorkspaceRow
	if err := json.Unmarshal(data, &rows); err != nil {
		return hostedWorkspaceRow{}, apperr.Wrap(err, "parse Supabase workspace")
	}
	if len(rows) == 0 {
		if strings.TrimSpace(handle) != "" {
			return hostedWorkspaceRow{}, apperr.New("workspace %q not found", handle)
		}
		return hostedWorkspaceRow{}, apperr.Usage("no workspace yet; run `earth watch apply -f earth.yaml` first")
	}
	return rows[0], nil
}

func newWatchWorkspaceCommand(env Environment) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "workspace",
		Short: "Inspect or update your viewer workspace",
	}
	cmd.AddCommand(newWorkspaceShowCommand(env), newWorkspaceUpdateCommand(env))
	return cmd
}

func newWorkspaceShowCommand(env Environment) *cobra.Command {
	var handle string
	cmd := &cobra.Command{
		Use:   "show",
		Short: "Show the workspace handle, theme, and viewer URL",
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
			if session.json {
				return session.printer.JSONValue(map[string]any{"workspace": workspace})
			}
			session.printer.Line("workspace %s", workspace.Handle)
			session.printer.Field("id", workspace.ID)
			if workspace.DisplayName != "" {
				session.printer.Field("name", workspace.DisplayName)
			}
			session.printer.Field("view", titleOr(workspace.DefaultView, "single"))
			session.printer.Field("accent", titleOr(workspace.themeAccent(), "—"))
			session.printer.Field("viewer", titleOr(deref(workspace.ViewerURL), "not deployed"))
			if workspace.CustomDomain != nil && *workspace.CustomDomain != "" {
				session.printer.Field("domain", *workspace.CustomDomain)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&handle, "handle", "", "workspace handle (default: the first owned workspace)")
	return cmd
}

func newWorkspaceUpdateCommand(env Environment) *cobra.Command {
	var (
		handle            string
		newHandle         string
		displayName       string
		accent            string
		defaultView       string
		customDomain      string
		clearCustomDomain bool
		viewerURL         string
		clearViewerURL    bool
	)
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Update the workspace handle, name, theme, or viewer settings",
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

			fields := map[string]any{}
			changed := cmd.Flags().Changed("handle") || cmd.Flags().Changed("display-name") ||
				cmd.Flags().Changed("accent") || cmd.Flags().Changed("default-view") ||
				cmd.Flags().Changed("custom-domain") || clearCustomDomain ||
				cmd.Flags().Changed("viewer-url") || clearViewerURL
			if !changed {
				return apperr.Usage("workspace update requires at least one flag")
			}
			if cmd.Flags().Changed("handle") {
				value := strings.TrimSpace(newHandle)
				if !workspaceHandlePattern.MatchString(value) {
					return apperr.Usage("handle must be 2-31 lowercase letters, digits, or hyphens, and start with a letter or digit")
				}
				fields["handle"] = value
			}
			if cmd.Flags().Changed("display-name") {
				fields["display_name"] = strings.TrimSpace(displayName)
			}
			if cmd.Flags().Changed("default-view") {
				view := strings.TrimSpace(defaultView)
				if view != "single" && view != "portfolio" && view != "embed" {
					return apperr.Usage("default view must be single, portfolio, or embed")
				}
				fields["default_view"] = view
			}
			if cmd.Flags().Changed("accent") {
				value := strings.TrimSpace(accent)
				if value != "" && !regexp.MustCompile(`^#[0-9a-fA-F]{6}$`).MatchString(value) {
					return apperr.Usage("accent must be a #rrggbb color")
				}
				var theme map[string]any
				if len(workspace.Theme) > 0 {
					if err := json.Unmarshal(workspace.Theme, &theme); err != nil {
						return apperr.Wrap(err, "parse workspace theme")
					}
				}
				if theme == nil {
					theme = map[string]any{}
				}
				if value == "" {
					delete(theme, "accent")
				} else {
					theme["accent"] = value
				}
				fields["theme"] = theme
			}
			if clearCustomDomain {
				fields["custom_domain"] = nil
			} else if cmd.Flags().Changed("custom-domain") {
				fields["custom_domain"] = strings.TrimSpace(customDomain)
			}
			if clearViewerURL {
				fields["viewer_url"] = nil
			} else if cmd.Flags().Changed("viewer-url") {
				value := strings.TrimRight(strings.TrimSpace(viewerURL), "/")
				if !strings.HasPrefix(value, "https://") && !strings.HasPrefix(value, "http://") {
					return apperr.Usage("viewer URL must start with http:// or https://")
				}
				fields["viewer_url"] = value
			}

			data, err := client.REST(cmd.Context(), http.MethodPatch,
				"/rest/v1/workspaces?id=eq."+url.QueryEscape(workspace.ID), fields, "return=representation")
			if err != nil {
				return apperr.Wrap(err, "update Supabase workspace")
			}
			var updated []hostedWorkspaceRow
			if err := json.Unmarshal(data, &updated); err != nil {
				return apperr.Wrap(err, "parse updated workspace")
			}
			if len(updated) == 0 {
				return apperr.New("Supabase did not return the updated workspace")
			}
			if session.json {
				return session.printer.JSONValue(map[string]any{"workspace": updated[0]})
			}
			session.printer.Line("✓ workspace updated")
			session.printer.Field("handle", updated[0].Handle)
			if updated[0].DisplayName != "" {
				session.printer.Field("name", updated[0].DisplayName)
			}
			session.printer.Field("view", titleOr(updated[0].DefaultView, "single"))
			session.printer.Field("accent", titleOr(updated[0].themeAccent(), "—"))
			return nil
		},
	}
	cmd.Flags().StringVar(&handle, "workspace", "", "current workspace handle (default: the first owned workspace)")
	cmd.Flags().StringVar(&newHandle, "handle", "", "new workspace handle")
	cmd.Flags().StringVar(&displayName, "display-name", "", "display name shown in the viewer")
	cmd.Flags().StringVar(&accent, "accent", "", "viewer accent color as #rrggbb")
	cmd.Flags().StringVar(&defaultView, "default-view", "", "single, portfolio, or embed")
	cmd.Flags().StringVar(&customDomain, "custom-domain", "", "custom domain pointing to the viewer")
	cmd.Flags().BoolVar(&clearCustomDomain, "clear-custom-domain", false, "remove the custom domain")
	cmd.Flags().StringVar(&viewerURL, "viewer-url", "", "public URL of the deployed viewer")
	cmd.Flags().BoolVar(&clearViewerURL, "clear-viewer-url", false, "remove the viewer URL")
	return cmd
}

func deref(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func workspaceSchemaError(err error) error {
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "viewer_url") {
		return apperr.New("the hosted schema is missing viewer_url; run `earth watch init` to apply pending migrations")
	}
	return err
}
