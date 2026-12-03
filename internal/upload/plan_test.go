package upload

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/karnull/tmux-telemetry/internal/sheet"
)

// a Monday, a Tuesday and a Saturday
var (
	monday   = time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC)
	tuesday  = monday.AddDate(0, 0, 1)
	saturday = monday.AddDate(0, 0, 5)
)

// day lays entries end to end from 09:00, as session, work and minutes
func day(date time.Time, entries ...any) sheet.Day {
	d := sheet.Day{Date: date}
	at := 9 * time.Hour
	for i := 0; i < len(entries); i += 3 {
		spent := time.Duration(entries[i+2].(int)) * time.Minute
		w := sheet.Work{Session: entries[i].(string), Context: entries[i+1].(string)}
		if w.Session == "lunch" {
			w = sheet.Work{Session: sheet.LunchBreak.Name(), Break: sheet.LunchBreak}
		}
		d.Entries = append(d.Entries, sheet.Entry{Work: w, Start: at, End: at + spent})
		at += spent
	}
	return d
}

func codes() Codes {
	var c Codes
	c.Internal = "INT"
	c.Set(Key{"orchard", "feature/pruning"}, "ORC")
	c.Set(Key{"orchard", "fix/ladder"}, "ORC")
	c.Set(Key{"lighthouse", "fix/lamp"}, "LGT")
	return c
}

func lines(d Day) string {
	var out []string
	for _, l := range d.Lines {
		out = append(out, l.Code+" "+sheet.Hours(l.Time)+" "+l.Comment())
	}
	return strings.Join(out, "\n")
}

func plan(t *testing.T, days ...sheet.Day) []Day {
	t.Helper()
	return planWith(t, codes(), days...)
}

func planWith(t *testing.T, c Codes, days ...sheet.Day) []Day {
	t.Helper()
	planned, left := Plan(Gather(days), c, 8*time.Hour)
	if len(left) > 0 {
		t.Errorf("%d day(s) left out", len(left))
	}
	return planned
}

func TestPlanADay(t *testing.T) {
	tests := []struct {
		name string
		day  sheet.Day
		want string
	}{
		{"a short day is topped up with Internal",
			day(monday, "orchard", "feature/pruning", 180, "lunch", "", 60, "lighthouse", "fix/lamp", 120, "Internal", "standup", 60),
			"ORC 3:00 orchard · feature/pruning\nLGT 2:00 lighthouse · fix/lamp\nINT 3:00 Internal · standup"},
		{"a long day has Internal trimmed",
			day(monday, "orchard", "feature/pruning", 360, "internal", "standup", 180),
			"ORC 6:00 orchard · feature/pruning\nINT 2:00 internal · standup"},
		{"a day of only Internal is Internal",
			day(monday, "Internal", "standup", 30, "Internal", "planning", 90),
			"INT 8:00 Internal · planning; Internal · standup"},
		{"with no Internal recorded, the topping up says so",
			day(monday, "lighthouse", "fix/lamp", 300),
			"LGT 5:00 lighthouse · fix/lamp\nINT 3:00 Internal"},
		{"work on the same code shares a line, the longest named first",
			day(monday, "orchard", "fix/ladder", 60, "orchard", "feature/pruning", 240, "orchard", "fix/ladder", 60),
			"ORC 6:00 orchard · feature/pruning; orchard · fix/ladder\nINT 2:00 Internal"},
		{"exactly the length leaves no room for Internal",
			day(monday, "orchard", "feature/pruning", 480, "Internal", "standup", 30),
			"ORC 8:00 orchard · feature/pruning"},
		{"with no other weekday to move to, the day runs over rather than lose time",
			day(monday, "orchard", "feature/pruning", 360, "lighthouse", "fix/lamp", 240, "Internal", "standup", 60),
			"ORC 6:00 orchard · feature/pruning\nLGT 4:00 lighthouse · fix/lamp"},
	}
	for _, tt := range tests {
		planned := plan(t, tt.day)
		if len(planned) != 1 {
			t.Fatalf("%s: got %d days", tt.name, len(planned))
		}
		if got := lines(planned[0]); got != tt.want {
			t.Errorf("%s: got\n%s\nwant\n%s", tt.name, got, tt.want)
		}
	}
}

// the week of Monday 7 December, which ends on Sunday the 13th
var (
	mon7  = time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	tue8  = mon7.AddDate(0, 0, 1)
	wed9  = mon7.AddDate(0, 0, 2)
	sat12 = mon7.AddDate(0, 0, 5)
	sun13 = mon7.AddDate(0, 0, 6)
)

func projects() Codes {
	var c Codes
	c.Internal = "INT"
	c.Set(Key{"projectA", "main"}, "A")
	c.Set(Key{"projectB", "main"}, "B")
	return c
}

func TestWeekendAndLongDaysMoveToOtherWeekdays(t *testing.T) {
	planned := planWith(t, projects(),
		day(mon7, "projectA", "main", 300, "projectB", "main", 120, "Internal", "", 120),
		day(tue8, "projectA", "main", 60, "projectB", "main", 120, "Internal", "", 300),
		day(sun13, "projectA", "main", 300, "Internal", "", 180),
	)
	want := []string{
		"A 6:00 projectA · main (+1:00 from Sun 13/12)\nB 2:00 projectB · main",
		"A 5:00 projectA · main (+4:00 from Sun 13/12)\nB 2:00 projectB · main\nINT 1:00 Internal",
	}
	if len(planned) != 2 {
		t.Fatalf("want Monday and Tuesday, got %d day(s)", len(planned))
	}
	for i, d := range planned {
		if got := lines(d); got != want[i] {
			t.Errorf("%s: got\n%s\nwant\n%s", d.Date.Format(dayForm), got, want[i])
		}
		if d.Total() != 8*time.Hour {
			t.Errorf("%s comes to %s", d.Date.Format(dayForm), sheet.Hours(d.Total()))
		}
	}

	// a long day gives its longest work's extra to the next day with room, and both say so
	planned = planWith(t, projects(),
		day(mon7, "projectA", "main", 420, "projectB", "main", 150),
		day(wed9, "projectB", "main", 60, "Internal", "", 60),
	)
	if got := lines(planned[0]); got != "A 5:30 projectA · main (1:30 moved to Wed 09/12)\nB 2:30 projectB · main" {
		t.Errorf("Monday:\n%s", got)
	}
	if got := lines(planned[1]); got != "A 1:30 projectA · main (+1:30 from Mon 07/12)\nB 1:00 projectB · main\nINT 5:30 Internal" {
		t.Errorf("Wednesday:\n%s", got)
	}
}

func TestEachWorksWeekMatchesTheRecords(t *testing.T) {
	days := []sheet.Day{
		day(mon7, "projectA", "main", 600, "projectB", "main", 125),
		day(tue8, "projectA", "main", 61, "Internal", "", 400),
		day(wed9, "projectB", "main", 539, "projectA", "main", 3),
		day(sat12, "projectB", "main", 77),
		day(sun13, "projectA", "main", 241, "projectB", "main", 13),
	}
	days[0].Entries[0].End += 40 * time.Second
	days[0].Entries[1].Start += 40 * time.Second
	days[0].Entries[1].End += 40 * time.Second
	planned := planWith(t, projects(), days...)

	got := map[string]time.Duration{}
	for _, d := range planned {
		for _, l := range d.Lines {
			got[l.Code] += l.Time
		}
	}
	// 600:40 + 61 + 3 + 241, and 125 + 539 + 77 + 13
	if got["A"] != 906*time.Minute || got["B"] != 754*time.Minute {
		t.Errorf("the week's time on each moved: A %s, B %s", sheet.Hours(got["A"]), sheet.Hours(got["B"]))
	}
	// 1,660 minutes of project work over three weekdays is 554 a day, at most, more than 8:00
	for _, d := range planned {
		if d.Total() > 554*time.Minute || d.Total() < 552*time.Minute {
			t.Errorf("%s comes to %s, want every day alike", d.Date.Format(dayForm), sheet.Hours(d.Total()))
		}
	}
}

func TestPartOfInternalGivesWayAsInternalDoes(t *testing.T) {
	c := codes()
	c.PartOfInternal("orchard", true)
	planned := planWith(t, c, day(monday, "orchard", "feature/pruning", 360, "lighthouse", "fix/lamp", 300, "Internal", "standup", 60))
	if got := lines(planned[0]); got != "LGT 5:00 lighthouse · fix/lamp\nINT 3:00 orchard · feature/pruning; Internal · standup" {
		t.Errorf("got\n%s", got)
	}
}

func TestWeekendsAndDaysWithoutWorkAreLeftOut(t *testing.T) {
	planned, left := Plan(Gather([]sheet.Day{
		day(monday, "lunch", "", 60),
		day(tuesday, "orchard", "feature/pruning", 60),
		day(saturday, "orchard", "feature/pruning", 120),
		day(sat12, "lighthouse", "fix/lamp", 120),
	}), codes(), 8*time.Hour)
	if len(planned) != 1 || !planned[0].Date.Equal(tuesday) || planned[0].Recorded != time.Hour {
		t.Fatalf("only Tuesday should be planned, got %+v", planned)
	}
	if got := lines(planned[0]); got != "ORC 3:00 orchard · feature/pruning (+2:00 from Sat 14/11)\nINT 5:00 Internal" {
		t.Errorf("Saturday's work goes to Tuesday:\n%s", got)
	}
	// a weekend in a week with no weekday worked has nowhere to go
	if len(left) != 1 || !left[0].Date.Equal(sat12) {
		t.Errorf("left out: %+v", left)
	}
}

func TestKeys(t *testing.T) {
	work := Gather([]sheet.Day{
		day(monday, "orchard", "fix/ladder", 30, "Internal", "standup", 60, "lighthouse", "fix/lamp", 60),
		day(tuesday, "orchard", "feature/pruning", 120, "Lighthouse", "fix/lamp", 10),
	})
	var got []string
	for _, k := range Keys(work) {
		got = append(got, k.Description())
	}
	// sessions as named, Internal never, and in a session the longest first
	want := "lighthouse · fix/lamp|Lighthouse · fix/lamp|orchard · feature/pruning|orchard · fix/ladder"
	if strings.Join(got, "|") != want {
		t.Errorf("got %q", strings.Join(got, "|"))
	}
}

func TestCodesSaveAndSuggest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "replicon", "codes.json")
	c := codes()
	if got := c.Suggest(Key{"orchard", "feature/new"}); got != "ORC" {
		t.Errorf("new work in orchard should be offered its last code, got %q", got)
	}
	if got := c.Suggest(Key{"harbour", "main"}); got != "" {
		t.Errorf("a new session has nothing to offer, got %q", got)
	}
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadCodes(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Internal != "INT" || loaded.Code(Key{"lighthouse", "fix/lamp"}) != "LGT" || loaded.Code(Key{"INTERNAL", "x"}) != "INT" ||
		loaded.Suggest(Key{"orchard", "feature/new"}) != "ORC" {
		t.Errorf("got %+v", loaded)
	}
	if empty, err := LoadCodes(filepath.Join(t.TempDir(), "none.json")); err != nil || empty.Internal != "" {
		t.Errorf("nothing saved: %+v, %v", empty, err)
	}
}

func TestASessionCodeCoversAllItsWork(t *testing.T) {
	c := codes()
	c.SetSession("orchard", "ORCHARD")
	if got := c.Code(Key{"orchard", "feature/never-seen"}); got != "ORCHARD" {
		t.Errorf("new work in orchard should take its session's code, got %q", got)
	}
	if got := c.Code(Key{"lighthouse", "fix/lamp"}); got != "LGT" {
		t.Errorf("another session keeps its own, got %q", got)
	}

	path := filepath.Join(t.TempDir(), "codes.json")
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	loaded, _ := LoadCodes(path)
	if loaded.Session("orchard") != "ORCHARD" || loaded.Code(Key{"orchard", "fix/ladder"}) != "ORCHARD" {
		t.Errorf("the session's code wasn't kept: %+v", loaded)
	}
	loaded.SetSession("orchard", "")
	if got := loaded.Code(Key{"orchard", "fix/ladder"}); got != "ORC" {
		t.Errorf("without the session's code, work goes back to its own, got %q", got)
	}
}

func TestFolder(t *testing.T) {
	f := Folder{Records: t.TempDir()}
	if a, err := f.Account(); err != nil || a.Login != "" {
		t.Fatalf("no account yet: %+v, %v", a, err)
	}
	if err := f.SaveAccount(Account{Login: "pat", Services: "https://na9.replicon.com/Orchard/services/"}); err != nil {
		t.Fatal(err)
	}
	if a, _ := f.Account(); a.Login != "pat" {
		t.Errorf("got %+v", a)
	}

	if err := f.SaveToken("secret"); err != nil {
		t.Fatal(err)
	}
	if token, _ := f.Token(); token != "secret" {
		t.Errorf("got %q", token)
	}
	if info, _ := os.Stat(filepath.Join(f.Records, "replicon", "token")); info.Mode().Perm() != 0o600 {
		t.Errorf("the token can be read by others: %v", info.Mode())
	}

	at := time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC)
	first, _ := f.Keep(monday, []byte("{}"), at)
	second, _ := f.Keep(monday, []byte("{}"), at.Add(time.Second))
	kept, err := f.Kept()
	if err != nil || len(kept) != 2 || kept[0] != first || kept[1] != second || filepath.Dir(first) != filepath.Join(f.Records, "temp") {
		t.Errorf("got %v, %v", kept, err)
	}
}
