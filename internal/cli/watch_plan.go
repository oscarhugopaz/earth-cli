package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/oscarhugopaz/earth-cli/internal/apperr"
	"github.com/oscarhugopaz/earth-cli/internal/geometry"
	"github.com/oscarhugopaz/earth-cli/internal/watchplan"
	"github.com/oscarhugopaz/earth-cli/watch"
)

func newWatchPlanCommand(env Environment) *cobra.Command {
	var file string

	cmd := &cobra.Command{
		Use:   "plan -f earth.yaml",
		Short: "Resolve a watch into the portable runtime plans",
		Long: `Resolve every metric in an earth.yaml file into the portable plan
executed by the Earthwatch Edge Function. This does not write to Supabase and
does not run the observation.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(file) == "" {
				return apperr.Usage("watch plan requires --file/-f <earth.yaml>")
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

			return printResolvedPlans(env, session, spec.Metadata.Name, plans)
		},
	}

	cmd.Flags().StringVarP(&file, "file", "f", "", "watch YAML file")
	return cmd
}

func printResolvedPlans(env Environment, session *session, name string, plans []watchplan.Plan) error {
	result := struct {
		Watch string           `json:"watch"`
		Plans []watchplan.Plan `json:"metrics"`
	}{
		Watch: name,
		Plans: plans,
	}
	if session.json {
		return session.printer.JSONValue(result)
	}

	fmt.Fprintf(env.Stdout, "watch %s\n", name)
	for _, plan := range plans {
		fmt.Fprintf(env.Stdout, "\n  %s\n", plan.Observation)
		fmt.Fprintf(env.Stdout, "  collection   %s\n", plan.Collection)
		fmt.Fprintf(env.Stdout, "  processing   %s\n", plan.ProcessingCollection)
		fmt.Fprintf(env.Stdout, "  index        %s (%s)\n", plan.Title, plan.Index)
		if plan.Formula != "" {
			fmt.Fprintf(env.Stdout, "  formula      %s\n", plan.Formula)
		}
		fmt.Fprintf(env.Stdout, "  resolution   %gm\n", plan.ResolutionM)
		fmt.Fprintf(env.Stdout, "  interval     %s\n", plan.Interval)
		if plan.Mask != "" {
			fmt.Fprintf(env.Stdout, "  mask         %s\n", plan.Mask)
		}
		if plan.EstimatedPU > 0 {
			fmt.Fprintf(env.Stdout, "  estimate     ~%.2f PU\n", plan.EstimatedPU)
		}
	}
	return nil
}

func resolveWatchPlans(session *session, spec *watch.Watch) ([]watchplan.Plan, error) {
	selected, err := session.selectedProvider()
	if err != nil {
		return nil, err
	}
	start, end, _, err := parseTimeWindow("", "", spec.Spec.Window, nowUTC())
	if err != nil {
		return nil, apperr.Usage("%s", err)
	}
	bbox := geometry.BBox{
		MinLon: spec.Spec.Area.BBox[0],
		MinLat: spec.Spec.Area.BBox[1],
		MaxLon: spec.Spec.Area.BBox[2],
		MaxLat: spec.Spec.Area.BBox[3],
	}
	if err := bbox.Validate(); err != nil {
		return nil, apperr.Usage("%s", err)
	}

	plans := make([]watchplan.Plan, 0, len(spec.Spec.Metrics))
	for _, metric := range spec.Spec.Metrics {
		plan, err := watchplan.Build(selected, metric.Observation, session.provider, watchplan.Request{
			BBox:        &bbox,
			Start:       start,
			End:         end,
			Window:      spec.Spec.Window,
			Interval:    metric.Interval,
			ResolutionM: metric.Resolution,
			Index:       metric.Index,
		})
		if err != nil {
			return nil, err
		}
		plans = append(plans, plan)
	}
	return plans, nil
}
