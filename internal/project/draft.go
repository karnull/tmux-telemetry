package project

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/karnull/tmux-telemetry/internal/sheet"
)

// Scissors marks where a draft's reflection ends: everything below it is from the
// records, and is dropped on saving, the way git drops a commit message's comments.
const Scissors = "<!-- ------------------------ >8 ------------------------ -->"

// dateForm is day first, as timesheet reads and shows days everywhere
const dateForm = "02/01/2006"

// shownWork is as many of a project's work as the notes list before summing the rest
const shownWork = 20

// Template starts a project's first reflection.
func Template(name string) string {
	return "# " + name + `

## What I did

- 

## What went well

- 

## What I would do differently

- 

## What I learnt

- 
`
}

// Draft is the text opened in the editor: the reflection so far, or the template
// for a first one, and below the scissors what the records say about the project.
func Draft(p Project, saved string) string {
	if saved == "" {
		saved = Template(p.Name)
	}
	return strings.TrimRight(saved, "\n") + "\n\n" + Scissors + "\n" + Notes(p)
}

// Kept is what of an edited draft is saved: everything above the scissors.
func Kept(draft string) string {
	if above, _, ok := strings.Cut(draft, Scissors); ok {
		draft = above
	}
	kept := strings.TrimRight(draft, " \t\r\n")
	if kept == "" {
		return ""
	}
	return kept + "\n"
}

// Notes is what the records say about a project, to write the reflection from.
func Notes(p Project) string {
	var b strings.Builder
	b.WriteString("Nothing from the line above down is saved.\n\n")
	if !p.Recorded() {
		fmt.Fprintf(&b, "Nothing is recorded for %s.\n", p.Name)
		return b.String()
	}
	b.WriteString(Summary(p) + ".\n\n")

	rows := [][]string{{"Work", "Time", "First", "Last"}}
	for i, w := range p.Work {
		if i == shownWork {
			var rest time.Duration
			for _, w := range p.Work[shownWork:] {
				rest += w.Time
			}
			rows = append(rows, []string{fmt.Sprintf("and %d more", len(p.Work)-shownWork), sheet.Hours(rest), "", ""})
			break
		}
		rows = append(rows, []string{workName(w.Name), sheet.Hours(w.Time), w.First.Format(dateForm), w.Last.Format(dateForm)})
	}
	b.WriteString(columns(rows))
	return b.String()
}

// columns lines up plain text rows: the first column to the left, the rest,
// numbers and dates, to the right
func columns(rows [][]string) string {
	widths := make([]int, len(rows[0]))
	for _, row := range rows {
		for i, cell := range row {
			widths[i] = max(widths[i], lipgloss.Width(cell))
		}
	}
	var b strings.Builder
	for _, row := range rows {
		var line strings.Builder
		for i, cell := range row {
			gap := strings.Repeat(" ", widths[i]-lipgloss.Width(cell))
			if i == 0 {
				line.WriteString(cell + gap)
				continue
			}
			line.WriteString("  " + gap + cell)
		}
		b.WriteString(strings.TrimRight(line.String(), " ") + "\n")
	}
	return b.String()
}

// Summary is a project's time in a line: when, on how many days, and how long.
func Summary(p Project) string {
	if !p.Recorded() {
		return "Nothing recorded"
	}
	s := fmt.Sprintf("%s to %s, on %d of %d day(s), %s counted",
		p.First.Format(dateForm), p.Last.Format(dateForm), p.Days, p.Span(), sheet.Hours(p.Time))
	if p.Meetings > 0 {
		s += fmt.Sprintf(", %s of it in meetings", sheet.Hours(p.Meetings))
	}
	return s
}

func workName(name string) string {
	if name == "" {
		return "(no branch)"
	}
	return name
}
