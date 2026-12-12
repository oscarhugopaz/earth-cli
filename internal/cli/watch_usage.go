package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/oscarhugopaz/earth-cli/internal/apperr"
	"github.com/oscarhugopaz/earth-cli/internal/supabase"
	"github.com/oscarhugopaz/earth-cli/internal/watchplan"
	"github.com/oscarhugopaz/earth-cli/watch"
)

type usageWatchRow struct {
	ID        string `json:"id"`
	Slug      string `json:"slug"`
	Cadence   string `json:"cadence"`
	TTL       string `json:"ttl"`
	ExpiresAt string `json:"expires_at"`
	Metrics   []struct {
		Plan watchplan.Plan `json:"plan"`
	} `json:"watch_metrics"`
}

type usageWorkspace struct {
	Workspace   hostedWorkspaceRow `json:"workspace"`
	WatchLimit  int                `json:"watch_limit"`
	MetricLimit int                `json:"metric_limit"`
	Watchers    []usageWatchRow    `json:"watches"`
}

const (
	watchQuotaActive = 10
	watchQuotaMetric = 3
	watchQuotaTTL    = 90 * 24 * time.Hour
)

func newWatchUsageCommand(env Environment) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "usage",
		Short: "Show quota and processing-unit estimates for hosted watches",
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
			workspaces, err := fetchWorkspaces(cmd.Context(), client, authSession.UserID)
			if err != nil {
				return err
			}
			if len(workspaces) == 0 {
				return apperr.Usage("no workspace yet; run `earth watch apply -f earth.yaml` first")
			}
			report := make([]usageWorkspace, 0, len(workspaces))
			for _, workspace := range workspaces {
				watches, err := fetchUsageWatches(cmd.Context(), client, workspace.ID)
				if err != nil {
					return err
				}
				report = append(report, usageWorkspace{
					Workspace:   workspace,
					WatchLimit:  watchQuotaActive,
					MetricLimit: watchQuotaMetric,
					Watchers:    watches,
				})
			}

			if session.json {
				return session.printer.JSONValue(map[string]any{"workspaces": report})
			}
			for _, entry := range report {
				session.printer.Line("workspace %s", entry.Workspace.Handle)
				session.printer.Field("active", fmtInt(len(entry.Watchers))+" / "+fmtInt(entry.WatchLimit)+" watches")
				if len(entry.Watchers) == 0 {
					session.printer.Line("")
					continue
				}
				rows := make([][]string, 0, len(entry.Watchers))
				for _, watcher := range entry.Watchers {
					metrics := len(watcher.Metrics)
					puRun := 0.0
					for _, metric := range watcher.Metrics {
						puRun += metric.Plan.EstimatedPU
					}
					runsPerDay := runsPerDay(watcher.Cadence)
					rows = append(rows, []string{
						watcher.Slug,
						fmtInt(metrics) + " / " + fmtInt(entry.MetricLimit),
						watcher.Cadence,
						timeUntil(watcher.ExpiresAt),
						fmtFloat(puRun) + " PU/run",
						fmtFloat(puRun*runsPerDay) + " PU/day",
					})
				}
				session.printer.Table([]string{"SLUG", "METRICS", "CADENCE", "EXPIRES", "PU/RUN", "PU/DAY"}, rows)
				session.printer.Line("")
			}
			return nil
		},
	}
	return cmd
}

func fetchUsageWatches(ctx context.Context, client *supabase.Client, workspaceID string) ([]usageWatchRow, error) {
	data, err := client.REST(ctx, http.MethodGet,
		"/rest/v1/watches?workspace_id=eq."+url.QueryEscape(workspaceID)+
			"&status=eq.active&select=id,slug,cadence,ttl,expires_at,watch_metrics(plan)&order=created_at.asc", nil, "")
	if err != nil {
		return nil, apperr.Wrap(err, "read Supabase watches")
	}
	var rows []usageWatchRow
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, apperr.Wrap(err, "parse Supabase watches")
	}
	return rows, nil
}

func runsPerDay(cadence string) float64 {
	duration, err := watch.ParseDuration(cadence)
	if err != nil || duration <= 0 {
		return 1
	}
	return float64(24*time.Hour) / float64(duration)
}

func timeUntil(value string) string {
	when, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return "—"
	}
	remaining := time.Until(when)
	if remaining <= 0 {
		return "expired"
	}
	days := int(remaining.Hours() / 24)
	if days > 0 {
		return fmtInt(days) + "d"
	}
	return fmtInt(int(remaining.Hours())) + "h"
}

func fmtInt(value int) string {
	return strconv.Itoa(value)
}

func fmtFloat(value float64) string {
	return strconv.FormatFloat(value, 'f', 2, 64)
}
