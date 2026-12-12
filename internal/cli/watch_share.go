package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/spf13/cobra"

	"github.com/oscarhugopaz/earth-cli/internal/apperr"
	"github.com/oscarhugopaz/earth-cli/internal/supabase"
)

type shareWatchRow struct {
	ID         string `json:"id"`
	Slug       string `json:"slug"`
	Visibility string `json:"visibility"`
	ShareToken string `json:"share_token"`
	Workspace  *struct {
		Handle    string  `json:"handle"`
		ViewerURL *string `json:"viewer_url"`
	} `json:"workspaces"`
}

func newWatchShareCommand(env Environment) *cobra.Command {
	var rotate bool
	cmd := &cobra.Command{
		Use:   "share <slug>",
		Short: "Print the viewer link for a watch",
		Long: `Print the viewer link for a watch. Unlisted and private watches include
their share token. Use --rotate to revoke the old link and generate a new token.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			session, err := newSession(cmd, env)
			if err != nil {
				return err
			}
			client, _, err := hostedClient(cmd, env)
			if err != nil {
				return err
			}
			slug := strings.TrimSpace(args[0])
			row, err := fetchShareWatch(cmd.Context(), client, slug)
			if err != nil {
				return err
			}
			if rotate {
				token, err := generateShareToken()
				if err != nil {
					return err
				}
				data, err := client.REST(cmd.Context(), http.MethodPatch,
					"/rest/v1/watches?id=eq."+url.QueryEscape(row.ID),
					map[string]any{"share_token": token}, "return=representation")
				if err != nil {
					return apperr.Wrap(err, "rotate share token")
				}
				var updated []shareWatchRow
				if err := json.Unmarshal(data, &updated); err != nil {
					return apperr.Wrap(err, "parse rotated watch")
				}
				if len(updated) == 0 {
					return apperr.New("Supabase did not return the rotated watch")
				}
				// The PATCH representation does not embed the workspace.
				updated[0].Workspace = row.Workspace
				row = updated[0]
			}
			if row.Workspace == nil || strings.TrimSpace(row.Workspace.Handle) == "" {
				return apperr.New("watch %q has no workspace handle", slug)
			}
			base := deref(row.Workspace.ViewerURL)
			if strings.TrimSpace(base) == "" {
				return apperr.Usage("the workspace has no viewer yet; run `earth watch viewer deploy` first")
			}
			token := ""
			if row.Visibility != "public" {
				token = row.ShareToken
			}
			shareURL := viewerRouteURL(base, row.Workspace.Handle, row.Slug, token)

			if session.json {
				return session.printer.JSONValue(map[string]any{
					"slug":        row.Slug,
					"visibility":  row.Visibility,
					"share_token": row.ShareToken,
					"url":         shareURL,
					"rotated":     rotate,
				})
			}
			if rotate {
				session.printer.Line("✓ share link rotated")
			}
			session.printer.Line("%s", shareURL)
			if row.Visibility != "public" {
				session.printer.Field("token", row.ShareToken)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&rotate, "rotate", false, "generate a new share token and revoke the old link")
	return cmd
}

func fetchShareWatch(ctx context.Context, client *supabase.Client, slug string) (shareWatchRow, error) {
	data, err := client.REST(ctx, http.MethodGet,
		"/rest/v1/watches?slug=eq."+url.QueryEscape(slug)+
			"&select=id,slug,visibility,share_token,workspaces(handle,viewer_url)", nil, "")
	if err != nil {
		return shareWatchRow{}, workspaceSchemaError(apperr.Wrap(err, "read Supabase watch"))
	}
	var rows []shareWatchRow
	if err := json.Unmarshal(data, &rows); err != nil {
		return shareWatchRow{}, apperr.Wrap(err, "parse Supabase watch")
	}
	if len(rows) == 0 {
		return shareWatchRow{}, apperr.New("watch %q not found or not owned by this user", slug)
	}
	return rows[0], nil
}

func generateShareToken() (string, error) {
	buffer := make([]byte, 32)
	if _, err := rand.Read(buffer); err != nil {
		return "", apperr.Wrap(err, "generate share token")
	}
	return hex.EncodeToString(buffer), nil
}
