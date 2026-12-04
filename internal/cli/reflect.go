package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/karnull/tmux-telemetry/internal/project"
)

func projectReflectCommand(env Env, opts *options) *cobra.Command {
	return &cobra.Command{
		Use:   "reflect [project]",
		Short: "Write down what was done in a project, and how it went",
		Long: `Opens a project's reflection in $VISUAL or $EDITOR (vi without either), and
saves it on quitting the editor. A first reflection starts from headings for what
was done, what went well, what would be done differently and what was learnt.

Below the reflection, past a scissors line, is what the records say about the
project: when it was worked on, for how long, and on which branches, folders and
labels. It is there to write from, and is never saved.

Without a project, it lists every one, numbered, and asks which. The name can be
given in any case. Reflections are kept as Markdown, one file each, in a projects
folder beside the records. Emptying the reflection, or an editor that fails,
leaves it as it was.`,
		Example: `timesheet project reflect Minecraft
timesheet project reflect`,
		Args:              usageArgs(cobra.MaximumNArgs(1)),
		ValidArgsFunction: completeProjects(env, opts),
		RunE: func(cmd *cobra.Command, args []string) error {
			return reflectOn(env, *opts, args)
		},
	}
}

// completeProjects offers the names of the projects, the latest worked on first.
func completeProjects(env Env, opts *options) cobra.CompletionFunc {
	return func(_ *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		list, _, err := projects(Env{Stderr: io.Discard}, opts.records())
		if err != nil {
			return nil, cobra.ShellCompDirectiveError
		}
		names := make([]cobra.Completion, len(list))
		for i, p := range list {
			names[i] = p.Name
		}
		return names, cobra.ShellCompDirectiveNoFileComp | cobra.ShellCompDirectiveKeepOrder
	}
}

func reflectOn(env Env, opts options, args []string) error {
	dir := opts.records()
	list, _, err := projects(env, dir)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return fmt.Errorf("no projects recorded in %s", dir)
	}

	p, chosen, err := pick(env, list, args, "Reflect on which project? ")
	if err != nil || !chosen {
		return err
	}

	store := project.StoreBeside(dir)
	saved, err := store.Read(p.Name)
	if err != nil {
		return err
	}
	edited, err := edit(env, project.Draft(p, saved))
	if err != nil {
		return err
	}

	kept := project.Kept(edited)
	switch {
	case kept == "":
		_, err = fmt.Fprintf(env.Stdout, "The reflection on %s was left empty, so it stays as it was.\n", p.Name)
	case saved == "" && kept == project.Kept(project.Template(p.Name)):
		_, err = fmt.Fprintf(env.Stdout, "Nothing was written, so %s has no reflection yet.\n", p.Name)
	case kept == project.Kept(saved):
		_, err = fmt.Fprintf(env.Stdout, "The reflection on %s is unchanged.\n", p.Name)
	default:
		if err := store.Write(p.Name, kept); err != nil {
			return err
		}
		_, err = fmt.Fprintf(env.Stdout, "Saved the reflection on %s to %s\n", p.Name, store.Path(p.Name))
	}
	return err
}

// pick is the project named, or asks which when none is.
func pick(env Env, list []project.Project, args []string, question string) (project.Project, bool, error) {
	if len(args) == 0 {
		return choose(env, list, question)
	}
	p, ok := project.Find(list, args[0])
	if !ok {
		return p, false, usagef("no project is called %q; timesheet project list shows every one", args[0])
	}
	return p, true, nil
}

// choose lists the projects, numbered, and asks for one by its number or name,
// until it gets one. Nothing typed, or the end of the input, chooses none.
func choose(env Env, list []project.Project, question string) (project.Project, bool, error) {
	for i, p := range list {
		fmt.Fprintf(env.Stdout, "%*d. %s\n", len(strconv.Itoa(len(list))), i+1, p.Name)
	}
	in := bufio.NewScanner(env.Stdin)
	for {
		fmt.Fprint(env.Stdout, "\n"+question)
		if !in.Scan() {
			fmt.Fprintln(env.Stdout)
			return project.Project{}, false, in.Err()
		}
		answer := strings.TrimSpace(in.Text())
		if answer == "" {
			return project.Project{}, false, nil
		}
		if n, err := strconv.Atoi(answer); err == nil && n >= 1 && n <= len(list) {
			return list[n-1], true, nil
		}
		if p, ok := project.Find(list, answer); ok {
			return p, true, nil
		}
		fmt.Fprintf(env.Stdout, "Pick a number from 1 to %d, or a project's name.\n", len(list))
	}
}

// edit opens text in the user's editor and gives back what it was saved as. A
// draft the editor failed on is kept, so nothing typed into it is lost.
func edit(env Env, text string) (string, error) {
	draft, err := os.CreateTemp("", "timesheet-reflection-*.md")
	if err != nil {
		return "", err
	}
	path := draft.Name()
	if _, err := draft.WriteString(text); err != nil {
		draft.Close()
		os.Remove(path)
		return "", err
	}
	if err := draft.Close(); err != nil {
		os.Remove(path)
		return "", err
	}

	if editor, err := openEditor(env, path); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return "", fmt.Errorf("%s exited with status %d, so nothing was saved; the draft is in %s", editor, exit.ExitCode(), path)
		}
		return "", fmt.Errorf("%s: %w; the draft is in %s", editor, err, path)
	}

	edited, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	os.Remove(path)
	return string(edited), nil
}

// openEditor opens a file in $VISUAL or $EDITOR, or vi without either, and waits
// for it to close. It says which editor it ran.
func openEditor(env Env, path string) (string, error) {
	editor := env.Getenv("VISUAL")
	if editor == "" {
		editor = env.Getenv("EDITOR")
	}
	if editor == "" {
		editor = "vi"
	}
	// the editor can carry its own arguments, such as code --wait, as git allows
	cmd := exec.Command("sh", "-c", editor+` "$1"`, "sh", path)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return editor, cmd.Run()
}
