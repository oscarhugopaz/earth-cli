package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/oscarhugopaz/earth-cli/internal/apperr"
	"github.com/oscarhugopaz/earth-cli/internal/geometry"
	"github.com/oscarhugopaz/earth-cli/internal/observation"
	"github.com/oscarhugopaz/earth-cli/watch"
)

func newWatchCommand(env Environment) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "watch",
		Short: "Manage ephemeral Earth watches",
		Long: `Manage ephemeral Earth observations defined in earth.yaml.

Today the local path is available: "earth watch run" executes the watch once
and writes a snapshot. The hosted path uses the user's own Supabase project:
the blueprint and the run-watches Edge Function live in watch/supabase.

The hosted commands ("earth watch init", "apply", "viewer deploy") are the next
milestone. They will never require a central Earthwatch account.`,
	}

	cmd.AddCommand(
		newWatchInitCommand(env),
		newWatchLoginCommand(env),
		newWatchLogoutCommand(env),
		newWatchPlanCommand(env),
		newWatchApplyCommand(env),
		newWatchListCommand(env),
		newWatchGetCommand(env),
		newWatchDeleteCommand(env),
		newWatchShareCommand(env),
		newWatchUsageCommand(env),
		newWatchWorkspaceCommand(env),
		newWatchViewerCommand(env),
		newWatchRunCommand(env),
		newWatchValidateCommand(env),
	)
	return cmd
}

func newWatchRunCommand(env Environment) *cobra.Command {
	var (
		file string
		out  string
	)

	cmd := &cobra.Command{
		Use:   "run [-f earth.yaml | <slug>]",
		Short: "Run a watch locally or run a hosted watch now",
		Long: `Without a slug, execute an earth.yaml locally and write data/<name>.json.
With a slug, execute that hosted watch synchronously in your Supabase Edge
Function and print the result.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				if strings.TrimSpace(file) != "" {
					return apperr.Usage("watch run accepts either --file/-f or a hosted slug, not both")
				}
				return runHostedWatch(cmd, env, args[0])
			}
			return runLocalWatch(cmd, env, file, out)
		},
	}

	cmd.Flags().StringVarP(&file, "file", "f", "", "watch YAML file (local run)")
	cmd.Flags().StringVar(&out, "out", "data", "output directory for the local JSON snapshot")
	return cmd
}

func runLocalWatch(cmd *cobra.Command, env Environment, file, out string) error {
	if strings.TrimSpace(file) == "" {
		return apperr.Usage("watch run requires --file/-f <earth.yaml> or a hosted watch slug")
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

	start, end, label, err := parseTimeWindow("", "", spec.Spec.Window, nowUTC())
	if err != nil {
		return apperr.Usage("%s", err)
	}

	bbox := geometry.BBox{
		MinLon: spec.Spec.Area.BBox[0],
		MinLat: spec.Spec.Area.BBox[1],
		MaxLon: spec.Spec.Area.BBox[2],
		MaxLat: spec.Spec.Area.BBox[3],
	}
	if err := bbox.Validate(); err != nil {
		return apperr.Usage("%s", err)
	}

	ttl, err := watch.ParseDuration(spec.Spec.TTL)
	if err != nil {
		return apperr.Usage("%s", err)
	}

	now := nowUTC()
	snapshot := &watch.Snapshot{
		Watch: watch.WatchSnapshot{
			Name:       spec.Metadata.Name,
			Title:      titleOr(spec.Metadata.Title, spec.Metadata.Name),
			Status:     "active",
			Area:       titleOr(spec.Metadata.Title, spec.Metadata.Name),
			BBox:       spec.Spec.Area.BBox,
			Window:     spec.Spec.Window,
			Every:      spec.Spec.Every,
			TTL:        spec.Spec.TTL,
			Visibility: spec.Spec.Visibility,
			CreatedAt:  now,
			ExpiresAt:  now.Add(ttl),
		},
		Metrics: make([]watch.MetricSnapshot, 0, len(spec.Spec.Metrics)),
		Source:  "live Copernicus CDSE run via earth-cli",
	}

	for _, metric := range spec.Spec.Metrics {
		result, err := session.engine.Observe(cmd.Context(), metric.Observation, session.provider, observation.Request{
			BBox:        &bbox,
			Start:       start,
			End:         end,
			PeriodLabel: label,
			Limit:       100,
			Resolution:  metric.Resolution,
			Interval:    metric.Interval,
			Index:       metric.Index,
		})
		if err != nil {
			return err
		}
		snapshot.Metrics = append(snapshot.Metrics, metricSnapshot(result))
	}

	if strings.TrimSpace(out) == "" {
		out = "data"
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return apperr.Wrap(err, "create output directory")
	}
	path := filepath.Join(out, spec.Metadata.Name+".json")
	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return apperr.Wrap(err, "encode snapshot")
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return apperr.Wrap(err, "write snapshot")
	}

	if session.json {
		return session.printer.JSONValue(snapshot)
	}
	watch.PrintSummary(env.Stdout, snapshot, path)
	return nil
}

func newWatchValidateCommand(env Environment) *cobra.Command {
	var file string

	cmd := &cobra.Command{
		Use:   "validate -f earth.yaml",
		Short: "Validate an earth.yaml definition",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(file) == "" {
				return apperr.Usage("watch validate requires --file/-f <earth.yaml>")
			}
			spec, err := watch.Load(file)
			if err != nil {
				return apperr.Usage("%s", err)
			}
			if err := validateWatchObservations(spec); err != nil {
				return err
			}
			fmt.Fprintf(env.Stdout, "ok %s · %d metrics · %s\n", spec.Metadata.Name, len(spec.Spec.Metrics), file)
			return nil
		},
	}

	cmd.Flags().StringVarP(&file, "file", "f", "", "watch YAML file")
	return cmd
}

func validateWatchObservations(spec *watch.Watch) error {
	for _, metric := range spec.Spec.Metrics {
		if _, ok := observation.Lookup(metric.Observation); !ok {
			return apperr.Usage("unknown observation %q\n\nAvailable observations:\n  %s",
				metric.Observation, strings.Join(observation.Names(), "\n  "))
		}
	}
	return nil
}

func metricSnapshot(result *observation.Result) watch.MetricSnapshot {
	out := watch.MetricSnapshot{
		Observation: result.Observation,
		Scenes:      result.Scenes,
		Series:      make([]watch.Point, 0),
	}
	out.MeanCloudCover = result.MeanCloudCover
	if result.BestScene != nil && result.BestScene.DateTime != nil {
		out.BestScene = result.BestScene.DateTime.UTC().Format(dateLayout)
	}
	if result.Index == nil {
		return out
	}

	out.Index = result.Index.Title
	out.Interval = result.Index.Interval
	for _, interval := range result.Index.Intervals {
		point := watch.Point{
			From:    interval.From.UTC().Format(dateLayout),
			To:      interval.To.UTC().Format(dateLayout),
			Mean:    interval.Mean,
			Min:     interval.Min,
			Max:     interval.Max,
			Samples: interval.SampleCount,
		}
		point.P10 = percentilePointer(interval.Percentiles, "10")
		point.P50 = percentilePointer(interval.Percentiles, "50")
		point.P90 = percentilePointer(interval.Percentiles, "90")
		out.Series = append(out.Series, point)
	}
	return out
}

func percentilePointer(values map[string]float64, key string) *float64 {
	if values == nil {
		return nil
	}
	if value, ok := values[key+".0"]; ok {
		return &value
	}
	if value, ok := values[key]; ok {
		return &value
	}
	return nil
}
