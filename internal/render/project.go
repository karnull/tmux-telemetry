package render

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"

	"github.com/karnull/tmux-telemetry/internal/project"
	"github.com/karnull/tmux-telemetry/internal/record"
	"github.com/karnull/tmux-telemetry/internal/sheet"
)

const dateForm = "02/01/2006"

// Projects is a numbered table of every project, the latest worked on first,
// with when each reflection was last written.
func Projects(t Theme, projects []project.Project, written map[string]time.Time) string {
	tbl := newTable(t).Headers("", "Project", "First", "Last", "Days", "Time", "Reflected")
	for i, p := range projects {
		reflected := ""
		if at, ok := written[p.Name]; ok {
			reflected = at.Format(dateForm)
		}
		first, last := t.faint("-"), t.faint("-")
		if p.Recorded() {
			first, last = p.First.Format(dateForm), p.Last.Format(dateForm)
		}
		tbl.Row(t.faint(strconv.Itoa(i+1)), t.Mark(p.Name)+" "+t.Paint(p.Name, p.Name),
			first, last, strconv.Itoa(p.Days), sheet.Hours(p.Time), reflected)
	}
	return tbl.StyleFunc(func(row, col int) lipgloss.Style {
		s := cellStyle(t, row == table.HeaderRow)
		if col == 0 || col == 4 || col == 5 {
			s = s.Align(lipgloss.Right)
		}
		return s
	}).String()
}

// Project is everything kept on one project: what the records say, and its
// reflection, or how to write one.
func Project(t Theme, p project.Project, reflection, path string) string {
	sections := []string{t.bold(t.Paint(p.Name, p.Name)) + "  " + t.faint(project.Summary(p))}
	if p.Recorded() {
		sections = append(sections, projectWork(t, p))
		if len(p.Months) > 1 {
			sections = append(sections, projectMonths(t, p))
		}
	}
	if reflection == "" {
		sections = append(sections, t.faint("No reflection yet: timesheet project reflect "+quote(p.Name)+" writes one."))
	} else {
		sections = append(sections, t.faint("Reflection, from "+path)+"\n\n"+strings.TrimRight(reflection, "\n"))
	}
	return strings.Join(sections, "\n\n") + "\n"
}

func projectWork(t Theme, p project.Project) string {
	tbl := newTable(t).Headers("Work", "Time", "Share", "First", "Last")
	for _, w := range p.Work {
		share := w.Time.Seconds() / p.Time.Seconds()
		name := w.Name
		if name == "" {
			name = t.faint("(no branch)")
		}
		tbl.Row(name, sheet.Hours(w.Time), fmt.Sprintf("%s %3.0f%%", pad(Bar(t, p.Name, share, shareWidth), shareWidth), 100*share),
			w.First.Format(dateForm), w.Last.Format(dateForm))
	}
	tbl.Row(t.bold("Total"), t.bold(sheet.Hours(p.Time)), "", "", "")
	return tbl.StyleFunc(func(row, col int) lipgloss.Style {
		s := cellStyle(t, row == table.HeaderRow)
		if col == 1 {
			s = s.Align(lipgloss.Right)
		}
		return s
	}).String()
}

// projectMonths is the time in each month from the first to the last, the
// months without any included, so the pace of the work shows
func projectMonths(t Theme, p project.Project) string {
	byMonth := map[record.Date]time.Duration{}
	var most time.Duration
	for _, m := range p.Months {
		byMonth[m.Start] = m.Time
		most = max(most, m.Time)
	}
	tbl := newTable(t).Headers("Month", "Time", "")
	first, last := p.Months[0].Start, p.Months[len(p.Months)-1].Start
	for month := first; !month.After(last); month = month.AddDate(0, 1, 0) {
		spent := byMonth[month]
		tbl.Row(month.Format("Jan 2006"), sheet.Hours(spent), Bar(t, p.Name, spent.Seconds()/most.Seconds(), 2*shareWidth))
	}
	return tbl.StyleFunc(func(row, col int) lipgloss.Style {
		s := cellStyle(t, row == table.HeaderRow)
		if col == 1 {
			s = s.Align(lipgloss.Right)
		}
		return s
	}).String()
}

// quote wraps a name with spaces or quotes in it so the command can be pasted
func quote(name string) string {
	if strings.ContainsAny(name, " \t'\"\\$`!*?[]{}()<>|&;#~") {
		return "'" + strings.ReplaceAll(name, "'", `'\''`) + "'"
	}
	return name
}
