package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/oscarhugopaz/earth-cli/internal/apperr"
	"github.com/oscarhugopaz/earth-cli/internal/supabase"
	"github.com/oscarhugopaz/earth-cli/watch"
)

type hostedWatchRow struct {
	ID          string          `json:"id"`
	Slug        string          `json:"slug"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Status      string          `json:"status"`
	Visibility  string          `json:"visibility"`
	BBox        []float64       `json:"bbox"`
	WindowLabel string          `json:"window_label"`
	Cadence     string          `json:"cadence"`
	TTL         string          `json:"ttl"`
	ExpiresAt   time.Time       `json:"expires_at"`
	NextRunAt   *time.Time      `json:"next_run_at"`
	LastRunAt   *time.Time      `json:"last_run_at"`
	LastError   *string         `json:"last_error"`
	ShareToken  string          `json:"share_token"`
	Metadata    json.RawMessage `json:"metadata"`
	Workspace   *struct {
		Handle string `json:"handle"`
	} `json:"workspaces"`
	Metrics []struct {
		Count int `json:"count"`
	} `json:"watch_metrics"`
}

type hostedMetricRow struct {
	ID                  string          `json:"id"`
	Observation         string          `json:"observation"`
	IndexName           *string         `json:"index_name"`
	ResolutionM         *float64        `json:"resolution_m"`
	AggregationInterval *string         `json:"aggregation_interval"`
	Plan                json.RawMessage `json:"plan"`
}

type hostedRunRow struct {
	ID           int64      `json:"id"`
	Status       string     `json:"status"`
	StartedAt    time.Time  `json:"started_at"`
	FinishedAt   *time.Time `json:"finished_at"`
	DurationMS   *int       `json:"duration_ms"`
	ErrorMessage *string    `json:"error_message"`
	Payload      any        `json:"payload"`
}

type hostedHookRow struct {
	WebhookURL         string   `json:"webhook_url"`
	AlertChangePercent *float64 `json:"alert_change_percent"`
}

type hostedSeriesRow struct {
	MetricID    string    `json:"metric_id"`
	FromTS      time.Time `json:"from_ts"`
	ToTS        time.Time `json:"to_ts"`
	MeanValue   *float64  `json:"mean_value"`
	P10         *float64  `json:"p10"`
	P50         *float64  `json:"p50"`
	P90         *float64  `json:"p90"`
	SampleCount *int64    `json:"sample_count"`
}

func (w hostedWatchRow) workspaceHandle() string {
	if w.Workspace != nil {
		return w.Workspace.Handle
	}
	return ""
}

func (w hostedWatchRow) metricCount() int {
	if len(w.Metrics) == 0 {
		return -1
	}
	return w.Metrics[0].Count
}

func hostedClient(cmd *cobra.Command, env Environment) (*supabase.Client, watch.Session, error) {
	cfg, err := loadHostedConfig(env)
	if err != nil {
		return nil, watch.Session{}, err
	}
	client := supabase.New(cfg.Supabase.URL, cfg.Supabase.AnonKey)

	authPath := watch.AuthPath(env.LookupEnv)
	if authPath == "" {
		return nil, watch.Session{}, apperr.New("cannot determine the watch auth path (HOME or XDG_CONFIG_HOME is required)")
	}
	authSession, found, err := watch.LoadSession(authPath)
	if err != nil {
		return nil, watch.Session{}, apperr.Wrap(err, "read watch session")
	}
	if !found || strings.TrimSpace(authSession.RefreshToken) == "" {
		return nil, watch.Session{}, apperr.Usage("this command requires a session; run `earth watch login --email <email>` first")
	}

	authSession, err = ensureAuthSession(cmd.Context(), client, authPath, authSession)
	if err != nil {
		return nil, watch.Session{}, err
	}
	client.SetAccessToken(authSession.AccessToken)

	if strings.TrimSpace(authSession.UserID) == "" {
		userID, email, err := client.User(cmd.Context())
		if err != nil {
			return nil, watch.Session{}, apperr.Wrap(err, "read authenticated Supabase user")
		}
		authSession.UserID = userID
		authSession.Email = titleOr(authSession.Email, email)
		if err := watch.SaveSession(authPath, authSession); err != nil {
			return nil, watch.Session{}, apperr.Wrap(err, "save watch session")
		}
	}
	return client, authSession, nil
}

func loadHostedConfig(env Environment) (watch.Config, error) {
	configPath := watch.ConfigPath(env.LookupEnv)
	cfg, found, err := watch.LoadConfig(configPath)
	if err != nil {
		return watch.Config{}, apperr.Wrap(err, "read watch config")
	}
	if !found || strings.TrimSpace(cfg.Supabase.URL) == "" || strings.TrimSpace(cfg.Supabase.AnonKey) == "" {
		return watch.Config{}, apperr.Usage("this command requires an initialized project; run `earth watch init` first")
	}
	return cfg, nil
}

func newWatchListCommand(env Environment) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the watches in your Supabase project",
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

			query := "/rest/v1/watches?select=id,slug,title,status,visibility,expires_at,last_run_at,next_run_at,last_error,metadata,workspaces!inner(handle),watch_metrics(count)" +
				"&workspaces.owner_id=eq." + url.QueryEscape(authSession.UserID) +
				"&order=created_at.desc"
			data, err := client.REST(cmd.Context(), http.MethodGet, query, nil, "")
			if err != nil {
				return apperr.Wrap(err, "list Supabase watches")
			}
			var watches []hostedWatchRow
			if err := json.Unmarshal(data, &watches); err != nil {
				return apperr.Wrap(err, "parse Supabase watches")
			}

			if session.json {
				return session.printer.JSONValue(map[string]any{"watches": watches})
			}
			if len(watches) == 0 {
				session.printer.Line("No watches found. Run `earth watch apply -f earth.yaml`.")
				return nil
			}
			rows := make([][]string, 0, len(watches))
			for _, watchRow := range watches {
				lastRun := "-"
				if watchRow.LastRunAt != nil {
					lastRun = watchRow.LastRunAt.UTC().Format("2006-01-02 15:04")
				}
				metrics := "-"
				if count := watchRow.metricCount(); count >= 0 {
					metrics = strconv.Itoa(count)
				}
				rows = append(rows, []string{
					watchRow.Slug,
					watchRow.Status,
					watchRow.Visibility,
					metrics,
					watchRow.ExpiresAt.UTC().Format("2006-01-02 15:04"),
					lastRun,
				})
			}
			session.printer.Table([]string{"SLUG", "STATUS", "VISIBILITY", "METRICS", "EXPIRES", "LAST RUN"}, rows)
			return nil
		},
	}
	return cmd
}

func newWatchGetCommand(env Environment) *cobra.Command {
	var seriesLimit int
	cmd := &cobra.Command{
		Use:   "get <slug>",
		Short: "Show a hosted watch, its metrics, and its latest series",
		Args:  cobra.ExactArgs(1),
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

			data, err := client.REST(cmd.Context(), http.MethodGet,
				"/rest/v1/watches?select=id,slug,title,description,status,visibility,bbox,window_label,cadence,ttl,expires_at,next_run_at,last_run_at,last_error,share_token,metadata,workspaces(handle),watch_metrics(id,observation,index_name,resolution_m,aggregation_interval,plan)&slug=eq."+url.QueryEscape(slug), nil, "")
			if err != nil {
				return apperr.Wrap(err, "read Supabase watch")
			}
			var watches []hostedWatchRow
			if err := json.Unmarshal(data, &watches); err != nil {
				return apperr.Wrap(err, "parse Supabase watch")
			}
			if len(watches) == 0 {
				return apperr.New("watch %q not found", slug)
			}
			watchRow := watches[0]

			var metrics []hostedMetricRow
			data, err = client.REST(cmd.Context(), http.MethodGet,
				"/rest/v1/watch_metrics?watch_id=eq."+url.QueryEscape(watchRow.ID)+"&select=id,observation,index_name,resolution_m,aggregation_interval,plan&order=observation.asc", nil, "")
			if err != nil {
				return apperr.Wrap(err, "read Supabase watch metrics")
			}
			if err := json.Unmarshal(data, &metrics); err != nil {
				return apperr.Wrap(err, "parse Supabase watch metrics")
			}

			data, err = client.REST(cmd.Context(), http.MethodGet,
				"/rest/v1/watch_runs?watch_id=eq."+url.QueryEscape(watchRow.ID)+"&select=id,status,started_at,finished_at,duration_ms,error_message,payload&order=started_at.desc&limit=5", nil, "")
			if err != nil {
				return apperr.Wrap(err, "read Supabase watch runs")
			}
			var runs []hostedRunRow
			if err := json.Unmarshal(data, &runs); err != nil {
				return apperr.Wrap(err, "parse Supabase watch runs")
			}

			limit := seriesLimit
			if limit <= 0 {
				limit = 200
			}
			data, err = client.REST(cmd.Context(), http.MethodGet,
				"/rest/v1/watch_series?watch_id=eq."+url.QueryEscape(watchRow.ID)+"&select=metric_id,from_ts,to_ts,mean_value,p10,p50,p90,sample_count&order=from_ts.desc&limit="+strconv.Itoa(limit), nil, "")
			if err != nil {
				return apperr.Wrap(err, "read Supabase watch series")
			}
			var series []hostedSeriesRow
			if err := json.Unmarshal(data, &series); err != nil {
				return apperr.Wrap(err, "parse Supabase watch series")
			}

			var hook *hostedHookRow
			data, err = client.REST(cmd.Context(), "GET",
				"/rest/v1/watch_hooks?watch_id=eq."+url.QueryEscape(watchRow.ID)+"&select=webhook_url,alert_change_percent&limit=1", nil, "")
			if err == nil {
				var hooks []hostedHookRow
				if unmarshalErr := json.Unmarshal(data, &hooks); unmarshalErr == nil && len(hooks) > 0 {
					hook = &hooks[0]
				}
			}

			if session.json {
				return session.printer.JSONValue(map[string]any{
					"watch":   watchRow,
					"metrics": metrics,
					"runs":    runs,
					"series":  series,
					"hook":    hook,
				})
			}

			session.printer.Line("watch %s", watchRow.Slug)
			if watchRow.Title != "" && watchRow.Title != watchRow.Slug {
				session.printer.Field("title", watchRow.Title)
			}
			session.printer.Field("workspace", watchRow.workspaceHandle())
			session.printer.Field("status", watchRow.Status+" ("+watchRow.Visibility+")")
			session.printer.Field("window", fmt.Sprintf("%s · every %s · ttl %s", watchRow.WindowLabel, watchRow.Cadence, watchRow.TTL))
			session.printer.Field("expires", watchRow.ExpiresAt.UTC().Format("2006-01-02 15:04 UTC"))
			if watchRow.LastRunAt != nil {
				value := watchRow.LastRunAt.UTC().Format("2006-01-02 15:04 UTC")
				if len(runs) > 0 {
					value += " · " + runs[0].Status
					if runs[0].DurationMS != nil {
						value += fmt.Sprintf(" (%dms)", *runs[0].DurationMS)
					}
				}
				session.printer.Field("last run", value)
			}
			if watchRow.NextRunAt != nil {
				session.printer.Field("next run", watchRow.NextRunAt.UTC().Format("2006-01-02 15:04 UTC"))
			}
			if watchRow.LastError != nil && *watchRow.LastError != "" {
				session.printer.Field("last error", *watchRow.LastError)
			}
			if watchRow.Visibility == "unlisted" && watchRow.ShareToken != "" {
				session.printer.Field("share", watchRow.ShareToken)
			}
			if hook != nil {
				session.printer.Field("webhook", hook.WebhookURL)
				if hook.AlertChangePercent != nil {
					session.printer.Field("alert", fmt.Sprintf("%.1f%% change", *hook.AlertChangePercent))
				}
			}

			if len(metrics) > 0 {
				session.printer.Line("")
				rows := make([][]string, 0, len(metrics))
				for _, metric := range metrics {
					indexName := "-"
					if metric.IndexName != nil {
						indexName = *metric.IndexName
					}
					interval := "-"
					if metric.AggregationInterval != nil {
						interval = *metric.AggregationInterval
					}
					resolution := "-"
					if metric.ResolutionM != nil {
						resolution = fmt.Sprintf("%gm", *metric.ResolutionM)
					}
					rows = append(rows, []string{metric.Observation, indexName, interval, resolution})
				}
				session.printer.Table([]string{"OBSERVATION", "INDEX", "INTERVAL", "RESOLUTION"}, rows)
			}

			if len(series) > 0 {
				session.printer.Line("")
				byMetric := make(map[string]hostedSeriesRow)
				for _, point := range series {
					if _, ok := byMetric[point.MetricID]; !ok {
						byMetric[point.MetricID] = point
					}
				}
				rows := make([][]string, 0, len(metrics))
				for _, metric := range metrics {
					point, ok := byMetric[metric.ID]
					if !ok {
						rows = append(rows, []string{metric.Observation, "-", "-", "-", "-"})
						continue
					}
					mean, p50 := "-", "-"
					if point.MeanValue != nil {
						mean = fmt.Sprintf("%.4f", *point.MeanValue)
					}
					if point.P50 != nil {
						p50 = fmt.Sprintf("%.4f", *point.P50)
					}
					rows = append(rows, []string{
						metric.Observation,
						point.FromTS.UTC().Format("2006-01-02"),
						point.ToTS.UTC().Format("2006-01-02"),
						mean,
						p50,
					})
				}
				session.printer.Table([]string{"OBSERVATION", "FROM", "TO", "MEAN", "P50"}, rows)
			}
			return nil
		},
	}
	cmd.Flags().IntVar(&seriesLimit, "series", 200, "maximum number of series points to read")
	return cmd
}

func newWatchDeleteCommand(env Environment) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "delete <slug>",
		Short: "Delete a hosted watch and its series",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			session, err := newSession(cmd, env)
			if err != nil {
				return err
			}
			slug := strings.TrimSpace(args[0])
			if !yes {
				return apperr.Usage("watch delete is destructive; pass --yes to confirm")
			}
			client, _, err := hostedClient(cmd, env)
			if err != nil {
				return err
			}
			data, err := client.REST(cmd.Context(), http.MethodDelete,
				"/rest/v1/watches?slug=eq."+url.QueryEscape(slug)+"&select=id,slug", nil, "return=representation")
			if err != nil {
				return apperr.Wrap(err, "delete Supabase watch")
			}
			var deleted []struct {
				ID   string `json:"id"`
				Slug string `json:"slug"`
			}
			if err := json.Unmarshal(data, &deleted); err != nil {
				return apperr.Wrap(err, "parse deleted watch")
			}
			if len(deleted) == 0 {
				return apperr.New("watch %q not found or not owned by this user", slug)
			}
			if session.json {
				return session.printer.JSONValue(map[string]any{"deleted": true, "slug": deleted[0].Slug, "id": deleted[0].ID})
			}
			session.printer.Line("✓ deleted %s", deleted[0].Slug)
			return nil
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "confirm the deletion")
	return cmd
}

func runHostedWatch(cmd *cobra.Command, env Environment, slug string) error {
	session, err := newSession(cmd, env)
	if err != nil {
		return err
	}
	client, _, err := hostedClient(cmd, env)
	if err != nil {
		return err
	}
	slug = strings.TrimSpace(slug)
	data, err := client.InvokeFunction(cmd.Context(), "run-watches", map[string]any{
		"mode": "run-watch",
		"slug": slug,
	})
	if err != nil {
		return apperr.Wrap(err, "run hosted watch")
	}
	var result struct {
		Mode    string `json:"mode"`
		Results []struct {
			Watch     string `json:"watch"`
			Status    string `json:"status"`
			Metrics   int    `json:"metrics"`
			Intervals int    `json:"intervals"`
			Error     string `json:"error"`
		} `json:"results"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return apperr.Wrap(err, "parse hosted run result")
	}
	if session.json {
		return session.printer.JSONValue(result)
	}
	if len(result.Results) == 0 {
		return apperr.New("the Edge Function returned no run result")
	}
	run := result.Results[0]
	session.printer.Line("✓ ran %s", run.Watch)
	session.printer.Field("status", run.Status)
	session.printer.Field("metrics", strconv.Itoa(run.Metrics))
	session.printer.Field("intervals", strconv.Itoa(run.Intervals))
	if run.Error != "" {
		session.printer.Field("error", run.Error)
	}
	return nil
}
