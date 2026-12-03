package render

import (
	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"

	"github.com/karnull/tmux-telemetry/internal/sheet"
	"github.com/karnull/tmux-telemetry/internal/upload"
)

// Upload is what each day sends to Replicon: each code's time and comment, and
// the time recorded, which Internal topped up or trimmed to the length set.
func Upload(t Theme, days []upload.Day) string {
	tbl := newTable(t).Headers("Day", "Code", "Time", "Recorded", "Comment")
	for _, d := range days {
		for i, l := range d.Lines {
			date := ""
			if i == 0 {
				date = d.Date.Format("Mon 02/01")
			}
			recorded := sheet.Hours(l.Recorded)
			if l.Recorded != l.Time {
				recorded = t.faint(recorded)
			}
			tbl.Row(date, l.Code, sheet.Hours(l.Time), recorded, l.Comment())
		}
		tbl.Row("", t.faint("Total"), t.bold(sheet.Hours(d.Total())), t.faint(sheet.Hours(d.Recorded)), "")
	}
	return tbl.StyleFunc(func(row, col int) lipgloss.Style {
		s := cellStyle(t, row == table.HeaderRow)
		if col == 2 || col == 3 {
			s = s.Align(lipgloss.Right)
		}
		return s
	}).String()
}
