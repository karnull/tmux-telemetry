package cli

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/charmbracelet/colorprofile"
	"github.com/spf13/cobra"

	"github.com/karnull/tmux-telemetry/internal/export"
	"github.com/karnull/tmux-telemetry/internal/project"
	"github.com/karnull/tmux-telemetry/internal/record"
	"github.com/karnull/tmux-telemetry/internal/render"
	"github.com/karnull/tmux-telemetry/internal/sheet"
)

func projectCommand(env Env, opts *options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "project",
		Short: "Every project across all the records",
		Long: `Every project across all the records, which is every session but External:
when it was first and last worked on, on how many days, and for how long.
Without a subcommand, it lists them.`,
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error { return listProjects(env, *opts) },
	}
	cmd.AddCommand(projectListCommand(env, opts))
	return cmd
}

func projectListCommand(env Env, opts *options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List every project, with when it was first and last worked on",
		Long: `Lists every project, the latest worked on first, with the first and last day
it was worked on, how many days it was worked on, and the time counted.`,
		Example: `timesheet project list
timesheet project list -f json`,
		Args: usageArgs(cobra.NoArgs),
		RunE: func(*cobra.Command, []string) error { return listProjects(env, *opts) },
	}
	cmd.Flags().StringVarP(&opts.format, "format", "f", "text", "output as text or json")
	return cmd
}

// projects gathers every project from every record kept.
func projects(env Env, dir string) ([]project.Project, error) {
	loaded, err := record.All(dir)
	if err != nil {
		return nil, err
	}
	if loaded.Skipped > 0 {
		fmt.Fprintf(env.Stderr, "timesheet: skipped %d unreadable record(s) in %s\n", loaded.Skipped, dir)
	}
	return project.Gather(sheet.Build(loaded.Records)), nil
}

func listProjects(env Env, opts options) error {
	profile, err := opts.profile(env)
	if err != nil {
		return err
	}
	dir := opts.records()
	list, err := projects(env, dir)
	if err != nil {
		return err
	}

	switch strings.ToLower(opts.format) {
	case "json":
		return export.Projects(env.Stdout, list)
	case "text":
		if len(list) == 0 {
			_, err := fmt.Fprintf(env.Stdout, "No projects recorded in %s.\n", dir)
			return err
		}
		theme := render.NewTheme(profile > colorprofile.ASCII, sessionsOf(list))
		out := &colorprofile.Writer{Forward: env.Stdout, Profile: profile}
		_, err := io.WriteString(out, render.Projects(theme, list)+"\n")
		return err
	}
	return usagef("--format takes text or json, not %q", opts.format)
}

// sessionsOf gives each project its colour, the longest first, as reports do
func sessionsOf(projects []project.Project) []sheet.Total {
	totals := make([]sheet.Total, len(projects))
	for i, p := range projects {
		totals[i] = sheet.Total{Work: sheet.Work{Session: p.Name}, Duration: p.Time}
	}
	sort.SliceStable(totals, func(i, j int) bool { return totals[i].Duration > totals[j].Duration })
	return totals
}

// usageArgs makes a mistake in the operands a usage error, as one in the flags is
func usageArgs(check cobra.PositionalArgs) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := check(cmd, args); err != nil {
			return UsageError{err}
		}
		return nil
	}
}
