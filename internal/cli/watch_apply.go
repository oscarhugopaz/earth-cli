package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/oscarhugopaz/earth-cli/internal/apperr"
	"github.com/oscarhugopaz/earth-cli/internal/supabase"
	"github.com/oscarhugopaz/earth-cli/internal/watchplan"
	"github.com/oscarhugopaz/earth-cli/watch"
)

type workspaceRow struct {
	ID     string `json:"id"`
	Handle string `json:"handle"`
}

type hostedWatchResult struct {
	WatchID   string    `json:"watch_id"`
	Slug      string    `json:"slug"`
	Workspace string    `json:"workspace"`
	Metrics   int       `json:"metrics"`
	ExpiresAt time.Time `json:"expires_at"`
}

func newWatchApplyCommand(env Environment) *cobra.Command {
	var (
		file   string
		handle string
		dryRun bool
	)

	cmd := &cobra.Command{
		Use:   "apply -f earth.yaml",
		Short: "Create or update a hosted watch in your Supabase project",
		Long: `Resolve an earth.yaml file and write the watch, metrics, and portable
plans to the user's Supabase project with the authenticated user's JWT.

Run "earth watch init" once and "earth watch login" before applying.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(file) == "" {
				return apperr.Usage("watch apply requires --file/-f <earth.yaml>")
			}
			spec, err := watch.Load(file)
			if err != nil {
				return apperr.Usage("%s", err)
			}
			if err := validateWatchObservations(spec); err != nil {
				return err
			}

			session, err := newSession(cmd, env)
			if err != nil {
				return err
			}
			plans, err := resolveWatchPlans(session, spec)
			if err != nil {
				return err
			}
			if dryRun {
				if err := printResolvedPlans(env, session, spec.Metadata.Name, plans); err != nil {
					return err
				}
				if !session.json {
					fmt.Fprintln(env.Stdout, "\nDry run: no Supabase writes.")
				}
				return nil
			}

			client, authSession, err := hostedClient(cmd, env)
			if err != nil {
				return err
			}

			profileHandle, err := fetchProfileHandle(cmd.Context(), client, authSession.UserID)
			if err != nil {
				return err
			}
			workspace, err := ensureWorkspace(cmd.Context(), client, authSession, profileHandle, handle)
			if err != nil {
				return err
			}
			result, err := applyHostedWatch(cmd.Context(), client, workspace, spec, plans)
			if err != nil {
				return err
			}

			if session.json {
				return session.printer.JSONValue(result)
			}
			fmt.Fprintln(env.Stdout, "✓ watch applied")
			fmt.Fprintf(env.Stdout, "  workspace  %s\n", result.Workspace)
			fmt.Fprintf(env.Stdout, "  watch      %s\n", result.WatchID)
			fmt.Fprintf(env.Stdout, "  slug       %s\n", result.Slug)
			fmt.Fprintf(env.Stdout, "  metrics    %d\n", result.Metrics)
			fmt.Fprintf(env.Stdout, "  expires    %s\n", result.ExpiresAt.Format("2006-01-02 15:04 UTC"))
			fmt.Fprintln(env.Stdout, "  first run  queued (cron every 5 minutes)")
			return nil
		},
	}

	cmd.Flags().StringVarP(&file, "file", "f", "", "watch YAML file")
	cmd.Flags().StringVar(&handle, "handle", "", "workspace handle to create if the user has none")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "resolve the plans without writing to Supabase")
	return cmd
}

func ensureAuthSession(ctx context.Context, client *supabase.Client, authPath string, session watch.Session) (watch.Session, error) {
	if session.ExpiresAt.After(time.Now().Add(time.Minute)) {
		return session, nil
	}
	refreshed, err := client.Refresh(ctx, session.RefreshToken)
	if err != nil {
		return watch.Session{}, apperr.Wrap(err, "refresh Supabase session; run `earth watch login` again")
	}
	session = watch.Session{
		AccessToken:  refreshed.AccessToken,
		RefreshToken: refreshed.RefreshToken,
		ExpiresAt:    refreshed.ExpiresAt,
		UserID:       titleOr(refreshed.UserID, session.UserID),
		Email:        titleOr(refreshed.Email, session.Email),
	}
	if err := watch.SaveSession(authPath, session); err != nil {
		return watch.Session{}, apperr.Wrap(err, "save watch session")
	}
	return session, nil
}

func fetchProfileHandle(ctx context.Context, client *supabase.Client, userID string) (string, error) {
	if strings.TrimSpace(userID) == "" {
		return "", apperr.New("the Supabase session has no user id; run `earth watch login` again")
	}
	data, err := client.REST(ctx, http.MethodGet,
		"/rest/v1/profiles?id=eq."+userID+"&select=handle", nil, "")
	if err != nil {
		return "", apperr.Wrap(err, "read Supabase profile")
	}
	var rows []struct {
		Handle string `json:"handle"`
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		return "", apperr.Wrap(err, "parse Supabase profile")
	}
	if len(rows) > 0 && strings.TrimSpace(rows[0].Handle) != "" {
		return rows[0].Handle, nil
	}
	return derivedHandle(userID), nil
}

func ensureWorkspace(ctx context.Context, client *supabase.Client, session watch.Session, profileHandle, requestedHandle string) (workspaceRow, error) {
	data, err := client.REST(ctx, http.MethodGet,
		"/rest/v1/workspaces?owner_id=eq."+session.UserID+"&select=id,handle&order=created_at.asc&limit=1", nil, "")
	if err != nil {
		return workspaceRow{}, apperr.Wrap(err, "read Supabase workspaces")
	}
	var existing []workspaceRow
	if err := json.Unmarshal(data, &existing); err != nil {
		return workspaceRow{}, apperr.Wrap(err, "parse Supabase workspaces")
	}
	if len(existing) > 0 {
		return existing[0], nil
	}

	handle := strings.TrimSpace(requestedHandle)
	if handle == "" {
		handle = profileHandle
	}
	if handle == "" {
		handle = derivedHandle(session.UserID)
	}
	displayName := titleOr(session.Email, handle)
	body := map[string]any{
		"owner_id":     session.UserID,
		"handle":       handle,
		"display_name": displayName,
		"theme":        map[string]any{},
		"default_view": "single",
	}
	data, err = client.REST(ctx, http.MethodPost, "/rest/v1/workspaces", body, "return=representation")
	if err != nil {
		return workspaceRow{}, apperr.Wrap(err, "create Supabase workspace")
	}
	var created []workspaceRow
	if err := json.Unmarshal(data, &created); err != nil {
		return workspaceRow{}, apperr.Wrap(err, "parse created workspace")
	}
	if len(created) == 0 {
		return workspaceRow{}, apperr.New("Supabase did not return the created workspace")
	}
	return created[0], nil
}

func applyHostedWatch(ctx context.Context, client *supabase.Client, workspace workspaceRow, spec *watch.Watch, plans []watchplan.Plan) (hostedWatchResult, error) {
	ttl, err := watch.ParseDuration(spec.Spec.TTL)
	if err != nil {
		return hostedWatchResult{}, apperr.Usage("invalid ttl: %s", err)
	}
	now := time.Now().UTC()
	expiresAt := now.Add(ttl)

	watchBody := map[string]any{
		"workspace_id": workspace.ID,
		"slug":         spec.Metadata.Name,
		"title":        titleOr(spec.Metadata.Title, spec.Metadata.Name),
		"description":  spec.Metadata.Description,
		"status":       "active",
		"visibility":   spec.Spec.Visibility,
		"bbox":         spec.Spec.Area.BBox,
		"window_label": spec.Spec.Window,
		"cadence":      spec.Spec.Every,
		"ttl":          spec.Spec.TTL,
		"expires_at":   expiresAt.Format(time.RFC3339),
		"next_run_at":  now.Format(time.RFC3339),
	}
	data, err := client.REST(ctx, http.MethodPost, "/rest/v1/watches?on_conflict=slug", watchBody,
		"resolution=merge-duplicates,return=representation")
	if err != nil {
		return hostedWatchResult{}, apperr.Wrap(err, "apply Supabase watch")
	}
	var watches []struct {
		ID        string    `json:"id"`
		Slug      string    `json:"slug"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := json.Unmarshal(data, &watches); err != nil {
		return hostedWatchResult{}, apperr.Wrap(err, "parse applied watch")
	}
	if len(watches) == 0 {
		return hostedWatchResult{}, apperr.New("Supabase did not return the applied watch")
	}
	watchRow := watches[0]

	data, err = client.REST(ctx, http.MethodGet,
		"/rest/v1/watch_metrics?watch_id=eq."+watchRow.ID+"&select=id,observation,index_name", nil, "")
	if err != nil {
		return hostedWatchResult{}, apperr.Wrap(err, "read Supabase watch metrics")
	}
	var existing []struct {
		ID          string  `json:"id"`
		Observation string  `json:"observation"`
		IndexName   *string `json:"index_name"`
	}
	if err := json.Unmarshal(data, &existing); err != nil {
		return hostedWatchResult{}, apperr.Wrap(err, "parse Supabase watch metrics")
	}
	byKey := make(map[string]string, len(existing))
	for _, metric := range existing {
		indexName := ""
		if metric.IndexName != nil {
			indexName = *metric.IndexName
		}
		byKey[metricKey(metric.Observation, indexName)] = metric.ID
	}

	kept := make(map[string]bool, len(plans))
	created := make([]map[string]any, 0, len(plans))
	for _, plan := range plans {
		key := metricKey(plan.Observation, plan.Index)
		kept[key] = true
		fields := map[string]any{
			"observation":          plan.Observation,
			"index_name":           plan.Index,
			"resolution_m":         plan.ResolutionM,
			"aggregation_interval": plan.Interval,
			"plan":                 plan,
		}
		if id, ok := byKey[key]; ok {
			if _, err := client.REST(ctx, http.MethodPatch,
				"/rest/v1/watch_metrics?id=eq."+id, fields, "return=minimal"); err != nil {
				return hostedWatchResult{}, apperr.Wrap(err, "update Supabase watch metric")
			}
			continue
		}
		fields["watch_id"] = watchRow.ID
		created = append(created, fields)
	}

	stale := make([]string, 0)
	for key, id := range byKey {
		if !kept[key] {
			stale = append(stale, id)
		}
	}
	// Remove metrics that are no longer in the spec before inserting new ones,
	// otherwise the per-watch metric quota can reject a valid replacement.
	if len(stale) > 0 {
		if _, err := client.REST(ctx, http.MethodDelete,
			"/rest/v1/watch_metrics?id=in.("+strings.Join(stale, ",")+")", nil, "return=minimal"); err != nil {
			return hostedWatchResult{}, apperr.Wrap(err, "remove Supabase watch metrics")
		}
	}
	if len(created) > 0 {
		if _, err := client.REST(ctx, http.MethodPost, "/rest/v1/watch_metrics", created, "return=minimal"); err != nil {
			return hostedWatchResult{}, apperr.Wrap(err, "write Supabase watch metrics")
		}
	}

	if err := applyWatchHook(ctx, client, watchRow.ID, spec); err != nil {
		return hostedWatchResult{}, err
	}

	return hostedWatchResult{
		WatchID:   watchRow.ID,
		Slug:      watchRow.Slug,
		Workspace: workspace.Handle,
		Metrics:   len(plans),
		ExpiresAt: watchRow.ExpiresAt,
	}, nil
}

func derivedHandle(userID string) string {
	compact := strings.ReplaceAll(strings.TrimSpace(userID), "-", "")
	if len(compact) > 12 {
		compact = compact[:12]
	}
	if compact == "" {
		compact = "local"
	}
	return "user-" + compact
}

func metricKey(observation, indexName string) string {
	return observation + "\x00" + indexName
}

func watchHookBody(spec *watch.Watch) (map[string]any, bool) {
	if strings.TrimSpace(spec.Spec.Webhook) == "" {
		return nil, false
	}
	body := map[string]any{"webhook_url": spec.Spec.Webhook}
	if spec.Spec.Alert != nil {
		body["alert_change_percent"] = spec.Spec.Alert.ChangePercent
	}
	return body, true
}

func applyWatchHook(ctx context.Context, client *supabase.Client, watchID string, spec *watch.Watch) error {
	body, enabled := watchHookBody(spec)
	if !enabled {
		if _, err := client.REST(ctx, http.MethodDelete,
			"/rest/v1/watch_hooks?watch_id=eq."+url.QueryEscape(watchID), nil, "return=minimal"); err != nil {
			return apperr.Wrap(err, "remove Supabase watch hook")
		}
		return nil
	}
	body["watch_id"] = watchID
	if _, err := client.REST(ctx, http.MethodPost,
		"/rest/v1/watch_hooks?on_conflict=watch_id", body,
		"resolution=merge-duplicates,return=minimal"); err != nil {
		return apperr.Wrap(err, "write Supabase watch hook")
	}
	return nil
}
