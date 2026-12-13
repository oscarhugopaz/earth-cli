package cli

import (
	"github.com/spf13/cobra"

	"github.com/oscarhugopaz/earth-cli/internal/apperr"
	"github.com/oscarhugopaz/earth-cli/internal/output"
	"github.com/oscarhugopaz/earth-cli/internal/skill"
)

func newSkillCommand(env Environment) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "skill",
		Short: "Install the bundled Earth skill for coding agents",
	}
	var force bool
	install := &cobra.Command{
		Use:   "install",
		Short: "Install the Earth skill in the user home",
		Long: `Install the portable Earth skill included in this binary into
~/.agents/skills/earth/SKILL.md. No network or agent executable is required.

Identical files are unchanged. Different content requires --force. Symlinks
are rejected and other files are preserved. Agent trust is never modified.
Homebrew runs this command automatically after install and upgrade.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			home, _ := env.LookupEnv("HOME")
			if home == "" {
				home, _ = env.LookupEnv("USERPROFILE")
			}
			dir, err := skill.Target(home)
			if err != nil {
				return apperr.Usage("%s", err)
			}
			result, err := skill.Install(dir, force)
			if err != nil {
				return err
			}
			jsonOut, _ := cmd.Flags().GetBool("json")
			printer := output.New(env.Stdout, env.Stderr, jsonOut, false)
			if jsonOut {
				return printer.JSONValue([]skill.Result{result})
			}
			printer.Line("%s: %s", result.Status, result.Path)
			return nil
		},
	}
	install.Flags().BoolVar(&force, "force", false, "replace SKILL.md if its content differs")
	cmd.AddCommand(install)
	return cmd
}
