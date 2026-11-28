package cli

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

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
when it was first and last worked on, on how many days, and for how long, and
a reflection on each, written by hand, on what was done in it and how it went.
Without a subcommand, it lists them.`,
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error { return listProjects(env, *opts) },
	}
	cmd.AddCommand(projectListCommand(env, opts), projectShowCommand(env, opts), projectReflectCommand(env, opts))
	return cmd
}

func projectListCommand(env Env, opts *options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List every project, with when it was first and last worked on",
		Long: `Lists every project, the latest worked on first, with the first and last day
it was worked on, how many days it was worked on, the time counted, and when
its reflection was last written. A project with a reflection but no records,
such as one whose records were moved, is listed after the rest.`,
		Example: `timesheet project list
timesheet project list -f json`,
		Args: usageArgs(cobra.NoArgs),
		RunE: func(*cobra.Command, []string) error { return listProjects(env, *opts) },
	}
	cmd.Flags().StringVarP(&opts.format, "format", "f", "text", "output as text or json")
	return cmd
}

func projectShowCommand(env Env, opts *options) *cobra.Command {
	return &cobra.Command{
		Use:   "show [project]",
		Short: "Show what the records say about a project, and its reflection",
		Long: `Shows a project as the whole of the records sees it: when it was worked on, for
how long, the time on each branch, folder and label in it, and the time in each
month from the first to the last, followed by its reflection.

Without a project, it lists every one, numbered, and asks which.`,
		Example: `timesheet project show Minecraft
timesheet project show`,
		Args:              usageArgs(cobra.MaximumNArgs(1)),
		ValidArgsFunction: completeProjects(env, opts),
		RunE: func(_ *cobra.Command, args []string) error {
			return showProject(env, *opts, args)
		},
	}
}

func showProject(env Env, opts options, args []string) error {
	profile, err := opts.profile(env)
	if err != nil {
		return err
	}
	dir := opts.records()
	list, _, err := projects(env, dir)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return fmt.Errorf("no projects recorded in %s", dir)
	}
	p, chosen, err := pick(env, list, args, "Show which project? ")
	if err != nil || !chosen {
		return err
	}
	store := project.StoreBeside(dir)
	reflection, err := store.Read(p.Name)
	if err != nil {
		return err
	}

	theme := render.NewTheme(profile > colorprofile.ASCII, sessionsOf(list))
	out := &colorprofile.Writer{Forward: env.Stdout, Profile: profile}
	_, err = io.WriteString(out, render.Project(theme, p, reflection, store.Path(p.Name)))
	return err
}

// projects gathers every project from every record kept, and every one with a
// reflection, with when each reflection was last written.
func projects(env Env, dir string) ([]project.Project, map[string]time.Time, error) {
	loaded, err := record.All(dir)
	if err != nil {
		return nil, nil, err
	}
	if loaded.Skipped > 0 {
		fmt.Fprintf(env.Stderr, "timesheet: skipped %d unreadable record(s) in %s\n", loaded.Skipped, dir)
	}
	written, err := project.StoreBeside(dir).Written()
	if err != nil {
		return nil, nil, err
	}
	return project.WithReflections(project.Gather(sheet.Build(loaded.Records)), written), written, nil
}

func listProjects(env Env, opts options) error {
	profile, err := opts.profile(env)
	if err != nil {
		return err
	}
	dir := opts.records()
	list, written, err := projects(env, dir)
	if err != nil {
		return err
	}

	switch strings.ToLower(opts.format) {
	case "json":
		return export.Projects(env.Stdout, list, written, project.StoreBeside(dir))
	case "text":
		if len(list) == 0 {
			_, err := fmt.Fprintf(env.Stdout, "No projects recorded in %s.\n", dir)
			return err
		}
		theme := render.NewTheme(profile > colorprofile.ASCII, sessionsOf(list))
		out := &colorprofile.Writer{Forward: env.Stdout, Profile: profile}
		_, err := io.WriteString(out, render.Projects(theme, list, written)+"\n")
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
