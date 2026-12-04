package cli

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/colorprofile"
	"github.com/spf13/cobra"

	"github.com/karnull/tmux-telemetry/internal/allot"
	"github.com/karnull/tmux-telemetry/internal/record"
	"github.com/karnull/tmux-telemetry/internal/render"
	"github.com/karnull/tmux-telemetry/internal/sheet"
)

type exportOptions struct {
	yes, edit, print bool
	hours            string
	codes, internal  []string
}

func exportCommand(env Env, opts *options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "export [when]",
		Short: "Each weekday's time by project code, as CSV to copy into a timesheet",
		Long: `Puts each weekday's time under a project code, one for each piece of work:
every branch, folder and label in each session. The result is a CSV with a row
for each day and code, opened in $VISUAL or $EDITOR and deleted once it closes.
When the output isn't a terminal, the CSV is written to it instead.

Each day comes to 8 hours. Project work stays on the weekday it was done, up to
8 hours; the weekend's, and any beyond 8 hours, moves to the room left on the
week's other weekdays, the earliest first, so each project's week matches the
records. The Internal session, and any session made part of it, gives way: it has
whatever room is left, and none when there's none. A week with more project work
than its weekdays hold runs over every day alike. Each row's note names the work
its time went on, the same wherever the time lands.

It asks for the code of each piece of work, offering the one it was last given,
which Enter keeps, and keeps them beside the records. A session can have one
code for all its work: give it when asked, or answer any of its work with the
code and --all, or pass --code. Answering internal, or --internal, makes a
session part of Internal. Without a period, it exports the current week.`,
		Example: `# this week so far, asking for each code
timesheet export

# the previous week, with the codes kept, and no questions
timesheet export -pw -y

# one code for all of Minecraft's work, and Internal's
timesheet export --code Minecraft=GAME-042 --code Internal=ADMIN-001

# Roblox's time gives way as Internal's does, under its code
timesheet export --internal Roblox

# for a spreadsheet
timesheet export -y > week.csv`,
		Args: usageArgs(cobra.MaximumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				opts.when = args[0]
			}
			return runExport(env, *opts)
		},
	}
	f := cmd.Flags()
	f.SortFlags = false
	periodFlags(f, opts, false, "current")
	f.BoolVarP(&opts.export.yes, "yes", "y", false, "keep the codes saved, asking only for those missing")
	f.StringArrayVar(&opts.export.codes, "code", nil, "one code for all of a session's work, as SESSION=CODE; Internal=CODE for Internal's, SESSION=internal for part of it")
	f.StringArrayVar(&opts.export.internal, "internal", nil, "make a session part of Internal, its time giving way as Internal's does")
	f.StringVar(&opts.export.hours, "hours", "8", "the length of a day, such as 8, 7.5 or 7:30")
	f.BoolVarP(&opts.export.edit, "edit", "e", false, "open the CSV in the editor, even when the output isn't a terminal")
	f.BoolVar(&opts.export.print, "print", false, "write the CSV to the output, even when it is a terminal")
	return cmd
}

// dayLength reads --hours as hours, such as 7.5, or hours and minutes, such as 7:30.
func dayLength(s string) (time.Duration, error) {
	if h, m, ok := strings.Cut(s, ":"); ok {
		hours, err1 := strconv.Atoi(h)
		minutes, err2 := strconv.Atoi(m)
		if err1 == nil && err2 == nil && hours >= 0 && minutes >= 0 && minutes < 60 && hours*60+minutes > 0 && hours < 24 {
			return time.Duration(hours)*time.Hour + time.Duration(minutes)*time.Minute, nil
		}
	} else if hours, err := strconv.ParseFloat(s, 64); err == nil && hours > 0 && hours <= 24 {
		return time.Duration(hours * float64(time.Hour)).Round(time.Minute), nil
	}
	return 0, usagef("--hours takes a length of day such as 8, 7.5 or 7:30, not %q", s)
}

// unset says whether nothing on the command line picks a period
func (o options) unset() bool {
	return o.when == "" && !o.current && !o.previous && o.since == "" && o.until == "" &&
		o.day.value == "" && o.week.value == "" && o.month.value == ""
}

func runExport(env Env, opts options) error {
	length, err := dayLength(opts.export.hours)
	if err != nil {
		return err
	}
	if opts.export.edit && opts.export.print {
		return usagef("pick one of --edit or --print")
	}
	for _, session := range opts.export.internal {
		opts.export.codes = append(opts.export.codes, session+"="+partOfInternal)
	}
	if err := checkCodeFlags(opts.export.codes); err != nil {
		return err
	}
	if opts.unset() {
		opts.current = true
	}
	p, err := opts.resolve(record.DateOf(env.Now()))
	if err != nil {
		return err
	}
	// questions and notes go to stderr, so the CSV alone can go to the output
	profile, err := opts.profileFor(env, env.Stderr)
	if err != nil {
		return err
	}
	dir := opts.records()
	loaded, err := record.Load(dir, p.First, p.Last)
	if err != nil {
		return err
	}
	if loaded.Skipped > 0 {
		fmt.Fprintf(env.Stderr, "timesheet: skipped %d unreadable record(s) in %s\n", loaded.Skipped, dir)
	}
	days := sheet.Build(loaded.Records)
	work := allot.Gather(days)
	if len(work) == 0 {
		_, err := fmt.Fprintf(env.Stderr, "No work is recorded in %s, so there's nothing to export.\n", p.Title())
		return err
	}

	ask := &prompter{
		out:   &colorprofile.Writer{Forward: env.Stderr, Profile: profile},
		in:    bufio.NewScanner(env.Stdin),
		theme: render.NewTheme(profile > colorprofile.ASCII, sheet.Sessions(days)),
	}
	notice(ask, days)
	codes, err := allot.LoadCodes(allot.CodesFile(dir))
	if err != nil {
		return err
	}
	codeFlags(&codes, opts.export.codes, work)
	if err := askCodes(ask, &codes, work, opts.export, allot.CodesFile(dir)); err != nil {
		return err
	}

	planned, left := allot.Plan(work, codes, length)
	for _, w := range left {
		var spent time.Duration
		for _, d := range w.Spent {
			spent += d
		}
		fmt.Fprintf(ask.out, "%s has %s recorded, which is left out, as no weekday in its week has any work to move it to.\n",
			w.Date.Format("Monday 02/01"), sheet.Hours(spent))
	}
	for _, d := range planned {
		if d.Total() > length {
			fmt.Fprintf(ask.out, "%s comes to %s, as its week has more project work than its weekdays hold at %s a day.\n",
				d.Date.Format("Monday 02/01"), sheet.Hours(d.Total()), sheet.Hours(length))
		}
	}

	edit := opts.export.edit || (!opts.export.print && isTerminal(env.Stdout))
	if !edit {
		return writeCSV(env.Stdout, planned)
	}
	return editCSV(env, planned)
}

// profileFor is the colour profile for a stream other than the output.
func (o options) profileFor(env Env, w io.Writer) (colorprofile.Profile, error) {
	env.Stdout = w
	return o.profile(env)
}

// writeCSV writes a row for each day and code: the date, the weekday, the code,
// the time as H:MM, and the work it went on.
func writeCSV(w io.Writer, days []allot.Day) error {
	out := csv.NewWriter(w)
	_ = out.Write([]string{"date", "day", "code", "time", "note"})
	for _, d := range days {
		for _, l := range d.Lines {
			if l.Time > 0 {
				_ = out.Write([]string{d.Date.Format("02/01/2006"), d.Date.Format("Mon"), l.Code, sheet.Hours(l.Time), l.Comment()})
			}
		}
	}
	out.Flush()
	return out.Error()
}

// editCSV opens the CSV in the editor, and deletes it once the editor closes,
// whatever became of it there.
func editCSV(env Env, days []allot.Day) error {
	file, err := os.CreateTemp("", "timesheet-export-*.csv")
	if err != nil {
		return err
	}
	path := file.Name()
	defer os.Remove(path)
	if err := writeCSV(file, days); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if editor, err := openEditor(env, path); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return fmt.Errorf("%s exited with status %d", editor, exit.ExitCode())
		}
		return fmt.Errorf("%s: %w", editor, err)
	}
	return nil
}

// prompter asks questions one line at a time, in the sessions' colours.
type prompter struct {
	out   io.Writer
	in    *bufio.Scanner
	theme render.Theme
}

// ask puts a question, offering an answer that Enter keeps. The end of the
// input is an error, so a question nobody can answer stops the export.
func (p *prompter) ask(question, offered string) (string, error) {
	if offered != "" {
		question += " [" + offered + "]"
	}
	fmt.Fprint(p.out, question+": ")
	if !p.in.Scan() {
		fmt.Fprintln(p.out)
		if err := p.in.Err(); err != nil {
			return "", err
		}
		return "", errors.New("stopped at a question with no answer, so nothing was exported")
	}
	if answer := strings.TrimSpace(p.in.Text()); answer != "" {
		return answer, nil
	}
	return offered, nil
}

// askUntil asks until it has an answer, as a code can't be left empty
func (p *prompter) askUntil(question, offered string) (string, error) {
	for {
		code, err := p.ask(question, offered)
		if err != nil || code != "" {
			return code, err
		}
	}
}

// highlight sets a session's name, or its time, bold in its colour
func (p *prompter) highlight(session, text string) string {
	return p.theme.Heading(p.theme.Paint(session, text))
}

// notice says what of the period moves, and what may want seeing to first.
func notice(p *prompter, days []sheet.Day) {
	for _, d := range days {
		weekend := d.Date.Weekday() == time.Saturday || d.Date.Weekday() == time.Sunday
		switch {
		case weekend && d.Total() > 0:
			fmt.Fprintf(p.out, "%s has %s recorded; its project work moves to the weekdays.\n", d.Date.Format("Monday 02/01"), sheet.Hours(d.Total()))
		case !weekend && d.Unattended() > 0:
			fmt.Fprintf(p.out, "%s has %s UNATTENDED, which Internal stands in for; timesheet -i can say where it went first.\n",
				d.Date.Format("Monday 02/01"), sheet.Hours(d.Unattended()))
		}
	}
}

func checkCodeFlags(flags []string) error {
	for _, f := range flags {
		session, code, ok := strings.Cut(f, "=")
		if !ok || strings.TrimSpace(session) == "" || strings.TrimSpace(code) == "" {
			return usagef("--code takes SESSION=CODE, such as Minecraft=GAME-042, not %q", f)
		}
	}
	return nil
}

// codeFlags reads --code SESSION=CODE, matching the session as recorded in any case.
func codeFlags(codes *allot.Codes, flags []string, work []allot.Work) {
	recorded := map[string]string{}
	for _, w := range work {
		for _, k := range w.Order {
			recorded[strings.ToLower(k.Session)] = k.Session
		}
	}
	for _, f := range flags {
		session, code, _ := strings.Cut(f, "=")
		session, code = strings.TrimSpace(session), strings.TrimSpace(code)
		if allot.IsInternal(session) {
			codes.Internal = code
			continue
		}
		if spelt, ok := recorded[strings.ToLower(session)]; ok {
			session = spelt
		}
		if strings.EqualFold(code, partOfInternal) {
			codes.PartOfInternal(session, true)
			continue
		}
		codes.SetSession(session, code)
	}
}

// partOfInternal is the answer that makes a session part of Internal, whose
// time gives way as Internal's does, under Internal's code
const partOfInternal = "internal"

// sessionWide reads a code followed by --all, which goes to the whole session.
func sessionWide(answer string) (string, bool) {
	code, ok := strings.CutSuffix(answer, "--all")
	if code = strings.TrimSpace(code); !ok || code == "" {
		return answer, false
	}
	return code, true
}

// askCodes asks for a code for Internal and for each piece of work, offering
// what each had before. A session can take one code for all its work, or be part
// of Internal. With --yes, only what has no code yet is asked. The codes are
// saved as they come.
func askCodes(p *prompter, codes *allot.Codes, work []allot.Work, opts exportOptions, path string) error {
	given := map[string]bool{}
	for _, f := range opts.codes {
		session, _, _ := strings.Cut(f, "=")
		given[strings.ToLower(strings.TrimSpace(session))] = true
	}
	keys := allot.Keys(work)
	spent := map[allot.Key]time.Duration{}
	var internal time.Duration
	for _, w := range work {
		for k, d := range w.Spent {
			spent[k] += d
			if allot.IsInternal(k.Session) {
				internal += d
			}
		}
	}

	var bySession [][]allot.Key
	for i, k := range keys {
		if i == 0 || keys[i-1].Session != k.Session {
			bySession = append(bySession, nil)
		}
		bySession[len(bySession)-1] = append(bySession[len(bySession)-1], k)
	}
	missing := func(ks []allot.Key) bool {
		for _, k := range ks {
			if codes.Code(k) == "" {
				return true
			}
		}
		return false
	}

	intro := false
	start := func() {
		if !intro {
			fmt.Fprintln(p.out, "\nProject codes. Enter keeps the one in brackets, a code followed by --all goes\nto all of its session's work from now on, and internal makes the session part\nof Internal.")
			intro = true
		}
	}
	if !given["internal"] && (!opts.yes || codes.Internal == "") {
		start()
		fmt.Fprintf(p.out, "\n%s  %s, which tops up or trims each day\n", p.highlight(allot.Internal, allot.Internal), p.highlight(allot.Internal, sheet.Hours(internal)))
		code, err := p.askUntil("  Code", codes.Internal)
		if err != nil {
			return err
		}
		codes.Internal = code
		if err := codes.Save(path); err != nil {
			return err
		}
	}

	for _, ks := range bySession {
		session := ks[0].Session
		if given[strings.ToLower(session)] || (opts.yes && !missing(ks)) {
			continue
		}
		start()
		var total time.Duration
		for _, k := range ks {
			total += spent[k]
		}
		fmt.Fprintf(p.out, "\n%s  %s, %d piece(s) of work\n", p.highlight(session, session), p.highlight(session, sheet.Hours(total)), len(ks))

		// a session of one piece of work is asked once, where --all still serves
		all := codes.Session(session)
		if codes.Flexible(session) {
			all = partOfInternal
		}
		if len(ks) > 1 || all != "" {
			question := "  One code for all its work, or Enter to give each its own"
			if all != "" {
				question = "  One code for all its work, or - to give each its own"
			}
			answer, err := p.ask(question, all)
			if err != nil {
				return err
			}
			all, _ = sessionWide(answer)
			switch {
			case strings.EqualFold(all, partOfInternal):
				all = partOfInternal
				codes.PartOfInternal(session, true)
			case all == "-":
				all = ""
				codes.SetSession(session, "")
				codes.PartOfInternal(session, false)
			default:
				codes.SetSession(session, all)
			}
		}

		for _, k := range ks {
			if all != "" {
				break
			}
			name := k.Work
			if name == "" {
				name = "(no branch)"
			}
			code, err := p.askUntil("  "+name+"  "+p.theme.Paint(session, sheet.Hours(spent[k])), codes.Suggest(k))
			if err != nil {
				return err
			}
			c, wide := sessionWide(code)
			switch {
			case strings.EqualFold(c, partOfInternal):
				all = partOfInternal
				codes.PartOfInternal(session, true)
				fmt.Fprintf(p.out, "  All of %s's work is part of Internal.\n", session)
			case wide:
				all = c
				codes.SetSession(session, all)
				fmt.Fprintf(p.out, "  All of %s's work goes to %s.\n", session, all)
			default:
				codes.Set(k, code)
			}
		}
		if err := codes.Save(path); err != nil {
			return err
		}
	}
	return nil
}
