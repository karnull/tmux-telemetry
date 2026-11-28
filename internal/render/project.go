package render

import (
	"strconv"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"

	"github.com/karnull/tmux-telemetry/internal/project"
	"github.com/karnull/tmux-telemetry/internal/sheet"
)

const dateForm = "02/01/2006"

// Projects is a numbered table of every project, the latest worked on first.
func Projects(t Theme, projects []project.Project) string {
	tbl := newTable(t).Headers("", "Project", "First", "Last", "Days", "Time")
	for i, p := range projects {
		tbl.Row(t.faint(strconv.Itoa(i+1)), t.Mark(p.Name)+" "+t.Paint(p.Name, p.Name),
			p.First.Format(dateForm), p.Last.Format(dateForm), strconv.Itoa(p.Days), sheet.Hours(p.Time))
	}
	return tbl.StyleFunc(func(row, col int) lipgloss.Style {
		s := cellStyle(t, row == table.HeaderRow)
		if col == 0 || col >= 4 {
			s = s.Align(lipgloss.Right)
		}
		return s
	}).String()
}
