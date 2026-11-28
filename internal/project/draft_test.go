package project

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestDraftKeepsOnlyTheReflection(t *testing.T) {
	p := Gather(days(t, records))[1]
	draft := Draft(p, "")
	if !strings.HasPrefix(draft, Template("orchard")) {
		t.Errorf("a first draft starts with\n%s", draft)
	}
	notes := draft[strings.Index(draft, Scissors):]
	for _, want := range []string{"02/03/2026 to 04/03/2026, on 2 of 3 day(s), 4:15 counted, 0:30 of it in meetings", "feature/pruning  3:00  02/03/2026  02/03/2026"} {
		if !strings.Contains(notes, want) {
			t.Errorf("the notes don't say %q:\n%s", want, notes)
		}
	}

	edited := "# orchard\n\n- pruned the trees\n\n\n" + draft[strings.Index(draft, Scissors):]
	if got := Kept(edited); got != "# orchard\n\n- pruned the trees\n" {
		t.Errorf("kept %q", got)
	}
	if got := Kept(Draft(p, "- pruned the trees\n")); got != "- pruned the trees\n" {
		t.Errorf("a saved reflection came back as %q", got)
	}
	if got := Kept("  \n" + Scissors + "\nnotes"); got != "" {
		t.Errorf("an emptied draft kept %q", got)
	}
	if got := Kept("no scissors at all\n"); got != "no scissors at all\n" {
		t.Errorf("a draft without scissors kept %q", got)
	}
}

func TestNotesSumTheRestOfALongList(t *testing.T) {
	p := Project{Name: "orchard", Days: 1, First: time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)}
	p.Last = p.First
	for i := range shownWork + 3 {
		p.Work = append(p.Work, Work{Name: strings.Repeat("w", i+1), Time: time.Hour, First: p.First, Last: p.First})
	}
	if notes := Notes(p); !regexp.MustCompile(`\nand 3 more +3:00\n`).MatchString(notes) {
		t.Errorf("got\n%s", notes)
	}
	if notes := Notes(Project{Name: "harbour"}); !strings.Contains(notes, "Nothing is recorded for harbour.") {
		t.Errorf("got\n%s", notes)
	}
}
