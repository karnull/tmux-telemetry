package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/karnull/tmux-telemetry/internal/record"
	"github.com/karnull/tmux-telemetry/internal/render"
	"github.com/karnull/tmux-telemetry/internal/replicon"
	"github.com/karnull/tmux-telemetry/internal/sheet"
	"github.com/karnull/tmux-telemetry/internal/upload"
)

type uploadOptions struct {
	dryRun, yes, retry bool
	hours              string
	codes, internal    []string
}

func uploadCommand(env Env, opts *options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "upload [when]",
		Short: "Upload the time to a Replicon timesheet",
		Long: `Uploads each weekday's time to Replicon, under a project code for each piece of
work: every branch, folder and label in each session.

Each day comes to 8 hours. Project work stays on the weekday it was done, up to
8 hours; the weekend's, and any beyond 8 hours, moves to the room left on the
week's other weekdays, the earliest first, so each project's week matches the
records. The Internal session, and any session made part of it, gives way: it has
whatever room is left, and none when there's none. A week with more project work
than its weekdays hold runs over every day alike. Each entry's comment names the
work its time went on, and any time moved to or from another day.

It asks for the code of each piece of work, offering the one it was last given,
which Enter keeps. A session can have one code for all its work: give it when
asked, or answer any of its work with the code and --all, or pass --code.
Answering internal, or --internal, makes a session part of Internal. Without a
period, it uploads the previous week.

On the first upload it asks for the Replicon login name and an access token,
made in Replicon, and keeps them beside the records; REPLICON_TOKEN takes the
token's place. What it sends is shown first, and sent once confirmed. Only the
uploaded days of the rows for its codes are replaced; every other row and day on
the timesheet is left as it was, and nothing is submitted. Each request waits in
temp/ beside the records until Replicon accepts it, so one that fails can be
sent again with --retry.`,
		Example: `# the previous week, asking for any code it doesn't know
timesheet upload

# this week so far, to see what would be sent
timesheet upload -cw --dry-run

# one code for all of Minecraft's work, and Internal's
timesheet upload --code Minecraft=GAME-042 --code Internal=ADMIN-001

# Roblox's time gives way as Internal's does, under its code
timesheet upload --internal Roblox

# with the codes kept, and no questions
timesheet upload -y

# send the requests Replicon didn't accept
timesheet upload --retry`,
		Args: usageArgs(cobra.MaximumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				opts.when = args[0]
			}
			return runUpload(cmd.Context(), env, *opts)
		},
	}
	f := cmd.Flags()
	f.SortFlags = false
	periodFlags(f, opts, false)
	f.BoolVarP(&opts.upload.dryRun, "dry-run", "n", false, "show what would be sent, and send nothing")
	f.BoolVarP(&opts.upload.yes, "yes", "y", false, "keep the codes saved, and send without asking")
	f.StringArrayVar(&opts.upload.codes, "code", nil, "one code for all of a session's work, as SESSION=CODE; Internal=CODE for Internal's, SESSION=internal for part of it")
	f.StringArrayVar(&opts.upload.internal, "internal", nil, "make a session part of Internal, its time giving way as Internal's does")
	f.StringVar(&opts.upload.hours, "hours", "8", "the length of a day, such as 8, 7.5 or 7:30")
	f.BoolVar(&opts.upload.retry, "retry", false, "send again the requests Replicon didn't accept")
	return cmd
}

// dayLength reads --hours as hours, such as 7.5, or hours and minutes, such as 7:30.
func dayLength(s string) (time.Duration, error) {
	if h, m, ok := strings.Cut(s, ":"); ok {
		hours, err1 := strconv.Atoi(h)
		minutes, err2 := strconv.Atoi(m)
		if err1 == nil && err2 == nil && hours >= 0 && minutes >= 0 && minutes < 60 && hours*60+minutes > 0 {
			return time.Duration(hours)*time.Hour + time.Duration(minutes)*time.Minute, nil
		}
	} else if hours, err := strconv.ParseFloat(s, 64); err == nil && hours > 0 && hours <= 24 {
		return time.Duration(hours * float64(time.Hour)).Round(time.Minute), nil
	}
	return 0, usagef("--hours takes a length of day such as 8, 7.5 or 7:30, not %q", s)
}

// prompter asks questions on the terminal, one line at a time.
type prompter struct {
	env Env
	in  *bufio.Scanner
}

func newPrompter(env Env) *prompter { return &prompter{env: env, in: bufio.NewScanner(env.Stdin)} }

// ask puts a question, offering an answer that Enter keeps. The end of the
// input is an error, so a question nobody can answer stops the upload.
func (p *prompter) ask(question, offered string) (string, error) {
	if offered != "" {
		question += " [" + offered + "]"
	}
	fmt.Fprint(p.env.Stdout, question+": ")
	if !p.in.Scan() {
		fmt.Fprintln(p.env.Stdout)
		if err := p.in.Err(); err != nil {
			return "", err
		}
		return "", errors.New("stopped at a question with no answer, so nothing was sent")
	}
	if answer := strings.TrimSpace(p.in.Text()); answer != "" {
		return answer, nil
	}
	return offered, nil
}

// secret asks without showing what's typed, where there's a terminal to hide it on.
func (p *prompter) secret(question string) (string, error) {
	f, ok := p.env.Stdin.(*os.File)
	if !ok || !term.IsTerminal(f.Fd()) {
		return p.ask(question, "")
	}
	fmt.Fprint(p.env.Stdout, question+": ")
	typed, err := term.ReadPassword(f.Fd())
	fmt.Fprintln(p.env.Stdout)
	return strings.TrimSpace(string(typed)), err
}

func (p *prompter) confirm(question string) (bool, error) {
	answer, err := p.ask(question+" [y/N]", "")
	return strings.EqualFold(answer, "y") || strings.EqualFold(answer, "yes"), err
}

func runUpload(ctx context.Context, env Env, opts options) error {
	length, err := dayLength(opts.upload.hours)
	if err != nil {
		return err
	}
	if opts.upload.retry && opts.upload.dryRun {
		return usagef("--retry sends what was kept, so it can't be used with --dry-run")
	}
	for _, session := range opts.upload.internal {
		opts.upload.codes = append(opts.upload.codes, session+"="+partOfInternal)
	}
	if err := checkCodeFlags(opts.upload.codes); err != nil {
		return err
	}
	folder := upload.Folder{Records: opts.records()}
	ask := newPrompter(env)
	if opts.upload.retry {
		return resend(ctx, env, folder, ask)
	}

	p, err := opts.resolve(record.DateOf(env.Now()))
	if err != nil {
		return err
	}
	profile, err := opts.profile(env)
	if err != nil {
		return err
	}
	loaded, err := record.Load(folder.Records, p.First, p.Last)
	if err != nil {
		return err
	}
	if loaded.Skipped > 0 {
		fmt.Fprintf(env.Stderr, "timesheet: skipped %d unreadable record(s) in %s\n", loaded.Skipped, folder.Records)
	}
	days := sheet.Build(loaded.Records)
	work := upload.Gather(days)
	if len(work) == 0 {
		_, err := fmt.Fprintf(env.Stdout, "No work is recorded in %s, so there's nothing to upload.\n", p.Title())
		return err
	}
	notice(env, days, work)

	codes, err := upload.LoadCodes(folder.Codes())
	if err != nil {
		return err
	}
	codeFlags(&codes, opts.upload.codes, work)
	if err := askCodes(env, ask, &codes, work, opts.upload, folder.Codes()); err != nil {
		return err
	}

	planned, left := upload.Plan(work, codes, length)
	for _, w := range left {
		var spent time.Duration
		for _, d := range w.Spent {
			spent += d
		}
		fmt.Fprintf(env.Stdout, "%s has %s recorded, which is left out, as no weekday in its week has any work to move it to.\n",
			w.Date.Format("Monday 02/01"), sheet.Hours(spent))
	}
	for _, d := range planned {
		if d.Total() > length {
			fmt.Fprintf(env.Stdout, "%s comes to %s, as its week has more project work than its weekdays hold at %s a day.\n",
				d.Date.Format("Monday 02/01"), sheet.Hours(d.Total()), sheet.Hours(length))
		}
	}
	theme := render.NewTheme(profile > colorprofile.ASCII, nil)
	out := &colorprofile.Writer{Forward: env.Stdout, Profile: profile}
	fmt.Fprintf(out, "\n%s\n%s\n", theme.Heading(p.Title()+", as "+sheet.Hours(length)+" a day"), render.Upload(theme, planned))
	if opts.upload.dryRun {
		_, err := fmt.Fprintln(env.Stdout, "Nothing was sent, as this was a dry run.")
		return err
	}
	if !opts.upload.yes {
		if ok, err := ask.confirm("\nSend this to Replicon?"); err != nil || !ok {
			if err == nil {
				fmt.Fprintln(env.Stdout, "Nothing was sent.")
			}
			return err
		}
	}

	client, user, err := connect(ctx, env, folder, ask)
	if err != nil {
		return err
	}
	return send(ctx, env, folder, client, user, planned)
}

// notice says what of the period won't be uploaded, and what may want seeing to first.
func notice(env Env, days []sheet.Day, work []upload.Work) {
	for _, d := range days {
		weekend := d.Date.Weekday() == time.Saturday || d.Date.Weekday() == time.Sunday
		switch {
		case weekend && d.Total() > 0:
			fmt.Fprintf(env.Stdout, "%s has %s recorded; its project work moves to the weekdays.\n", d.Date.Format("Monday 02/01"), sheet.Hours(d.Total()))
		case !weekend && d.Unattended() > 0:
			fmt.Fprintf(env.Stdout, "%s has %s UNATTENDED, which Internal stands in for; timesheet -i can say where it went first.\n",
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
func codeFlags(codes *upload.Codes, flags []string, work []upload.Work) {
	recorded := map[string]string{}
	for _, w := range work {
		for _, k := range w.Order {
			recorded[strings.ToLower(k.Session)] = k.Session
		}
	}
	for _, f := range flags {
		session, code, _ := strings.Cut(f, "=")
		session, code = strings.TrimSpace(session), strings.TrimSpace(code)
		if upload.IsInternal(session) {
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

// askCodes asks for a code for Internal and for each piece of work, offering
// what each had before. A session can take one code for all its work. With
// --yes, only what has no code yet is asked. The codes are saved as they come.
func askCodes(env Env, ask *prompter, codes *upload.Codes, work []upload.Work, opts uploadOptions, path string) error {
	given := map[string]bool{}
	for _, f := range opts.codes {
		session, _, _ := strings.Cut(f, "=")
		given[strings.ToLower(strings.TrimSpace(session))] = true
	}
	keys := upload.Keys(work)
	spent := map[upload.Key]time.Duration{}
	for _, w := range work {
		for k, d := range w.Spent {
			spent[k] += d
		}
	}

	var bySession [][]upload.Key
	for i, k := range keys {
		if i == 0 || keys[i-1].Session != k.Session {
			bySession = append(bySession, nil)
		}
		bySession[len(bySession)-1] = append(bySession[len(bySession)-1], k)
	}
	missing := func(ks []upload.Key) bool {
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
			fmt.Fprintln(env.Stdout, "\nProject codes. Enter keeps the one in brackets, a code followed by --all goes\nto all of its session's work from now on, and internal makes the session part\nof Internal.")
			intro = true
		}
	}
	if !given["internal"] && (!opts.yes || codes.Internal == "") {
		start()
		code, err := askUntil(ask, "\nInternal, which tops up or trims each day", codes.Internal)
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
		fmt.Fprintf(env.Stdout, "\n%s, %d piece(s) of work, %s\n", session, len(ks), sheet.Hours(total))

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
			answer, err := ask.ask(question, all)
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
			code, err := askUntil(ask, "  "+name+", "+sheet.Hours(spent[k]), codes.Suggest(k))
			if err != nil {
				return err
			}
			if c, _ := sessionWide(code); strings.EqualFold(c, partOfInternal) {
				all = partOfInternal
				codes.PartOfInternal(session, true)
				fmt.Fprintf(env.Stdout, "  All of %s's work is part of Internal.\n", session)
				continue
			}
			if c, ok := sessionWide(code); ok {
				all = c
				codes.SetSession(session, all)
				fmt.Fprintf(env.Stdout, "  All of %s's work goes to %s.\n", session, all)
				continue
			}
			codes.Set(k, code)
		}
		if err := codes.Save(path); err != nil {
			return err
		}
	}
	return nil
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

// askUntil asks until it has an answer, as a code can't be left empty
func askUntil(ask *prompter, question, offered string) (string, error) {
	for {
		code, err := ask.ask(question, offered)
		if err != nil || code != "" {
			return code, err
		}
	}
}

// connect finds the user's Replicon, asking for what isn't kept yet, and asks
// for a fresh token if the one kept is turned away.
func connect(ctx context.Context, env Env, folder upload.Folder, ask *prompter) (replicon.Client, replicon.Reference, error) {
	account, err := folder.Account()
	if err != nil {
		return replicon.Client{}, replicon.Reference{}, err
	}
	token, fromEnv := env.Getenv("REPLICON_TOKEN"), true
	if token == "" {
		fromEnv = false
		if token, err = folder.Token(); err != nil {
			return replicon.Client{}, replicon.Reference{}, err
		}
	}
	newToken := func(why string) error {
		fmt.Fprintln(env.Stdout, "\n"+why+" Make one in Replicon, for your own login, and paste it here.")
		t, err := ask.secret("Access token")
		if err != nil {
			return err
		}
		if t == "" {
			return errors.New("no access token was given, so nothing was sent")
		}
		token = t
		return folder.SaveToken(token)
	}
	if token == "" {
		if err := newToken("Replicon needs an access token to save to your timesheet."); err != nil {
			return replicon.Client{}, replicon.Reference{}, err
		}
	}
	if account.Login == "" {
		if account.Login, err = askUntil(ask, "Replicon login name", ""); err != nil {
			return replicon.Client{}, replicon.Reference{}, err
		}
		if err := folder.SaveAccount(account); err != nil {
			return replicon.Client{}, replicon.Reference{}, err
		}
	}

	client := replicon.Client{Token: token, Services: account.Services}
	for retried := false; ; retried = true {
		err = nil
		if client.Services == "" {
			client.Services, err = client.FindServices(ctx, replicon.Discovery)
			if err == nil {
				account.Services = client.Services
				err = folder.SaveAccount(account)
			}
		}
		var user replicon.Reference
		if err == nil {
			user, err = client.User(ctx, account.Login)
		}
		var fault *replicon.Error
		if err == nil || retried || fromEnv || !errors.As(err, &fault) || !fault.Unauthorised() {
			return client, user, err
		}
		if err := newToken("Replicon turned the access token away."); err != nil {
			return client, user, err
		}
		client.Token = token
	}
}

// send saves the days to each timesheet they fall in. Each request is kept in
// temp/ until Replicon accepts it.
func send(ctx context.Context, env Env, folder upload.Folder, client replicon.Client, user replicon.Reference, days []upload.Day) error {
	var sheets []replicon.Timesheet
	var entries [][]replicon.Entry
	for _, d := range days {
		i := -1
		for j, s := range sheets {
			if s.Holds(d.Date) {
				i = j
			}
		}
		if i < 0 {
			ref, err := client.TimesheetFor(ctx, user.URI, replicon.DateOf(d.Date))
			if err != nil {
				return err
			}
			sheet, err := client.Timesheet(ctx, ref.URI)
			if err != nil {
				return err
			}
			if !sheet.Holds(d.Date) {
				return fmt.Errorf("replicon gave a timesheet that doesn't hold %s", d.Date.Format("02/01/2006"))
			}
			i = len(sheets)
			sheets, entries = append(sheets, sheet), append(entries, nil)
		}
		for _, l := range d.Lines {
			if l.Time > 0 {
				entries[i] = append(entries[i], replicon.Entry{Day: d.Date, Code: l.Code, Time: l.Time, Comment: l.Comment()})
			}
		}
	}

	failed := 0
	for i, s := range sheets {
		start, end := s.DateRange.StartDate.Time(), s.DateRange.EndDate.Time()
		span := start.Format("02/01") + " - " + end.Format("02/01/2006")
		request := replicon.Put(s, entries[i])
		path, err := folder.Keep(start, request, env.Now())
		if err != nil {
			return err
		}
		if err := client.Put(ctx, request); err != nil {
			failed++
			fmt.Fprintf(env.Stderr, "timesheet: the timesheet for %s wasn't saved: %v\n  its request is kept in %s\n", span, err, path)
			continue
		}
		if err := os.Remove(path); err != nil {
			fmt.Fprintf(env.Stderr, "timesheet: saved, but %s couldn't be removed: %v\n", path, err)
		}
		fmt.Fprintf(env.Stdout, "Saved %d entr(ies) to the timesheet for %s. It is left for you to submit.\n", len(entries[i]), span)
	}
	if failed > 0 {
		return fmt.Errorf("%d timesheet(s) weren't saved; timesheet upload --retry sends what was kept again", failed)
	}
	return nil
}

// resend sends the requests kept in temp/ again, removing each one Replicon accepts.
func resend(ctx context.Context, env Env, folder upload.Folder, ask *prompter) error {
	kept, err := folder.Kept()
	if err != nil {
		return err
	}
	if len(kept) == 0 {
		_, err := fmt.Fprintf(env.Stdout, "Nothing in %s is waiting to be sent.\n", folder.Pending())
		return err
	}
	client, _, err := connect(ctx, env, folder, ask)
	if err != nil {
		return err
	}
	failed := 0
	for _, path := range kept {
		request, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := client.Put(ctx, request); err != nil {
			failed++
			fmt.Fprintf(env.Stderr, "timesheet: %s wasn't accepted: %v\n", path, err)
			continue
		}
		if err := os.Remove(path); err != nil {
			return err
		}
		fmt.Fprintf(env.Stdout, "Sent %s.\n", path)
	}
	if failed > 0 {
		return fmt.Errorf("%d request(s) still weren't accepted, and are kept", failed)
	}
	return nil
}
