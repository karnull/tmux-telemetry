package project

import (
	"strings"
	"testing"
	"time"

	"github.com/karnull/tmux-telemetry/internal/record"
	"github.com/karnull/tmux-telemetry/internal/sheet"
)

func days(t *testing.T, csv string) []sheet.Day {
	t.Helper()
	got, err := record.Parse(strings.NewReader(csv))
	if err != nil {
		t.Fatal(err)
	}
	return sheet.Build(got.Records)
}

const records = `timestamp,event,session,context
2026-03-02T09:00:00+11:00,focus,orchard,feature/pruning
2026-03-02T11:00:00+11:00,lunch,,
2026-03-02T12:00:00+11:00,focus,orchard,feature/pruning
2026-03-02T13:00:00+11:00,focus,External,Meeting
2026-03-02T14:00:00+11:00,focus,orchard,Meeting
2026-03-02T14:30:00+11:00,focus,orchard,Meeting
2026-03-04T09:00:00+11:00,focus,lighthouse,fix/lamp
2026-03-04T10:00:00+11:00,focus,orchard,Research
2026-03-04T10:45:00+11:00,focus,lighthouse,fix/lamp
2026-03-04T23:00:00+11:00,focus,lighthouse,fix/lamp
2026-03-05T00:00:00+11:00,focus,lighthouse,fix/lamp
2026-03-05T00:30:00+11:00,focus,lighthouse,fix/lamp
`

func TestGather(t *testing.T) {
	projects := Gather(days(t, records))
	var names []string
	for _, p := range projects {
		names = append(names, p.Name)
	}
	// External belongs to no project, and the latest worked on comes first
	if got := strings.Join(names, " "); got != "lighthouse orchard" {
		t.Fatalf("got %q", got)
	}

	lighthouse, orchard := projects[0], projects[1]
	date := func(d int) record.Date { return time.Date(2026, 3, d, 0, 0, 0, 0, time.UTC) }
	if !orchard.First.Equal(date(2)) || !orchard.Last.Equal(date(4)) || orchard.Days != 2 || orchard.Span() != 3 {
		t.Errorf("orchard ran %v to %v on %d of %d days", orchard.First, orchard.Last, orchard.Days, orchard.Span())
	}
	// two hours before lunch and one after, the half hour meeting, and the 45 minutes on the 4th; lunch is never counted
	if orchard.Time != 4*time.Hour+15*time.Minute || orchard.Meetings != 30*time.Minute {
		t.Errorf("orchard had %v, %v of it meetings", orchard.Time, orchard.Meetings)
	}
	if w := orchard.Work[0]; w.Name != "feature/pruning" || w.Time != 3*time.Hour || !w.Last.Equal(date(2)) {
		t.Errorf("orchard's longest work is %+v", w)
	}

	if len(orchard.Months) != 1 || orchard.Months[0].Time != orchard.Time {
		t.Errorf("orchard's months are %+v", orchard.Months)
	}

	// each day ends at its last record, so the hour to midnight isn't counted, but the day after is one of its own
	if !lighthouse.Last.Equal(date(5)) || lighthouse.Days != 2 || lighthouse.Time != 13*time.Hour+45*time.Minute {
		t.Errorf("lighthouse ran to %v on %d day(s) for %v", lighthouse.Last, lighthouse.Days, lighthouse.Time)
	}
}

func TestFind(t *testing.T) {
	projects := []Project{{Name: "Orchard"}, {Name: "orchard"}, {Name: "Lighthouse"}}
	for name, want := range map[string]string{"orchard": "orchard", "Orchard": "Orchard", "LIGHTHOUSE": "Lighthouse", "ORCHARD": "", "harbour": ""} {
		p, ok := Find(projects, name)
		if ok != (want != "") || p.Name != want {
			t.Errorf("%s found %q, %v; want %q", name, p.Name, ok, want)
		}
	}
}

func TestMonthsLeaveOutTheMonthsBetween(t *testing.T) {
	p := Gather(days(t, `timestamp,event,session,context
2026-01-30T09:00:00+11:00,focus,orchard,a
2026-01-30T10:00:00+11:00,focus,orchard,a
2026-04-01T09:00:00+11:00,focus,orchard,b
2026-04-01T09:30:00+11:00,focus,orchard,b
`))[0]
	if len(p.Months) != 2 || p.Months[0].Time != time.Hour || p.Months[1].Start.Month() != time.April || p.Months[1].Time != 30*time.Minute {
		t.Errorf("got %+v", p.Months)
	}
}
