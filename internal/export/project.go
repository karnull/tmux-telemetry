package export

import (
	"encoding/json"
	"io"
	"time"

	"github.com/karnull/tmux-telemetry/internal/project"
)

type jsonWork struct {
	Work    string `json:"work"`
	Minutes int    `json:"minutes"`
	First   string `json:"first"`
	Last    string `json:"last"`
}

type jsonProject struct {
	Name           string     `json:"name"`
	First          string     `json:"first,omitempty"`
	Last           string     `json:"last,omitempty"`
	Days           int        `json:"days"`
	SpanDays       int        `json:"span_days"`
	Minutes        int        `json:"minutes"`
	MeetingMinutes int        `json:"meeting_minutes"`
	Work           []jsonWork `json:"work"`
	Reflection     string     `json:"reflection,omitempty"`
	Reflected      string     `json:"reflected,omitempty"`
}

func projectJSON(p project.Project) jsonProject {
	out := jsonProject{Name: p.Name, Days: p.Days, SpanDays: p.Span(), Minutes: minutes(p.Time),
		MeetingMinutes: minutes(p.Meetings), Work: make([]jsonWork, 0, len(p.Work))}
	if p.Recorded() {
		out.First, out.Last = p.First.Format(time.DateOnly), p.Last.Format(time.DateOnly)
	}
	for _, w := range p.Work {
		out.Work = append(out.Work, jsonWork{Work: w.Name, Minutes: minutes(w.Time),
			First: w.First.Format(time.DateOnly), Last: w.Last.Format(time.DateOnly)})
	}
	return out
}

// Projects writes every project, the latest worked on first, with its work, in
// minutes and dates as YYYY-MM-DD, and where its reflection is kept and when it
// was last written, if it has one.
func Projects(w io.Writer, projects []project.Project, written map[string]time.Time, store project.Store) error {
	out := make([]jsonProject, 0, len(projects))
	for _, p := range projects {
		j := projectJSON(p)
		if at, ok := written[p.Name]; ok {
			j.Reflection, j.Reflected = store.Path(p.Name), at.Format(time.RFC3339)
		}
		out = append(out, j)
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}
