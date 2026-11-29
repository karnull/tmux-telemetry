// Package project gathers what every record says about each project, and keeps
// a reflection on each, written by hand, beside the records.
package project

import (
	"sort"
	"strings"
	"time"

	"github.com/karnull/tmux-telemetry/internal/record"
	"github.com/karnull/tmux-telemetry/internal/sheet"
)

// Work is one branch, folder or label in a project, and when it was worked on.
type Work struct {
	Name        string
	Time        time.Duration
	First, Last record.Date
}

// Month is the time a project had in one calendar month.
type Month struct {
	Start record.Date
	Time  time.Duration
}

// Project is a session as the whole of the records sees it: when it was first
// and last worked on, on how many days, for how long, and on what.
type Project struct {
	Name        string
	First, Last record.Date
	Days        int
	Time        time.Duration
	Meetings    time.Duration
	Work        []Work
	Months      []Month
}

// Recorded says whether the records hold any time for the project, which one
// known only by its reflection doesn't.
func (p Project) Recorded() bool { return p.Days > 0 }

// Span is the number of calendar days from the first to the last, both included.
func (p Project) Span() int {
	if !p.Recorded() {
		return 0
	}
	return int(p.Last.Sub(p.First).Hours()/24) + 1
}

// Gather sums each session's counted time across the days. External holds
// meetings that belong to no project, so it isn't one. The most recently worked
// on come first.
func Gather(days []sheet.Day) []Project {
	index := map[string]*Project{}
	works := map[string]map[string]*Work{}
	for _, d := range days {
		seen := map[string]bool{}
		for _, e := range d.Entries {
			if !e.Counted() || e.Session == sheet.External {
				continue
			}
			p, ok := index[e.Session]
			if !ok {
				p = &Project{Name: e.Session, First: d.Date}
				index[e.Session] = p
				works[e.Session] = map[string]*Work{}
			}
			if !seen[e.Session] {
				seen[e.Session] = true
				p.Days++
			}
			p.Last = d.Date
			p.Time += e.Duration()
			month := time.Date(d.Date.Year(), d.Date.Month(), 1, 0, 0, 0, 0, time.UTC)
			if n := len(p.Months); n == 0 || !p.Months[n-1].Start.Equal(month) {
				p.Months = append(p.Months, Month{Start: month})
			}
			p.Months[len(p.Months)-1].Time += e.Duration()
			if e.Context == sheet.Meeting {
				p.Meetings += e.Duration()
			}
			w, ok := works[e.Session][e.Context]
			if !ok {
				w = &Work{Name: e.Context, First: d.Date}
				works[e.Session][e.Context] = w
			}
			w.Time += e.Duration()
			w.Last = d.Date
		}
	}

	projects := make([]Project, 0, len(index))
	for name, p := range index {
		for _, w := range works[name] {
			p.Work = append(p.Work, *w)
		}
		sort.Slice(p.Work, func(i, j int) bool {
			if p.Work[i].Time != p.Work[j].Time {
				return p.Work[i].Time > p.Work[j].Time
			}
			return p.Work[i].Name < p.Work[j].Name
		})
		projects = append(projects, *p)
	}
	Sort(projects)
	return projects
}

// Sort puts the most recently worked on first, and any known only by their
// reflection after every one recorded.
func Sort(projects []Project) {
	sort.SliceStable(projects, func(i, j int) bool {
		a, b := projects[i], projects[j]
		if !a.Last.Equal(b.Last) {
			return a.Last.After(b.Last)
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
}

// Find picks a project by name: as spelt if one is, else regardless of case if
// only one matches.
func Find(projects []Project, name string) (Project, bool) {
	var folded []Project
	for _, p := range projects {
		if p.Name == name {
			return p, true
		}
		if strings.EqualFold(p.Name, name) {
			folded = append(folded, p)
		}
	}
	if len(folded) == 1 {
		return folded[0], true
	}
	return Project{}, false
}
