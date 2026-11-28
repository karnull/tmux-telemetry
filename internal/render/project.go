package render

import (
	"strconv"
	"time"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"

	"github.com/karnull/tmux-telemetry/internal/project"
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
