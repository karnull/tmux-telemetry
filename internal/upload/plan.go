// Package upload works out what goes on a Replicon timesheet: each weekday's
// work under its project code, with the weekend's and any over a day's length
// moved to the week's other weekdays, and Internal giving way to make room.
package upload

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/karnull/tmux-telemetry/internal/record"
	"github.com/karnull/tmux-telemetry/internal/sheet"
)

// Internal is the session whose time is trimmed or added to so each day comes to
// its set length, as the plugin spells it.
const Internal = "Internal"

// IsInternal says whether a session is Internal, in any case, as the plugin reads it.
func IsInternal(session string) bool { return strings.EqualFold(session, Internal) }

// Key is a piece of work that takes a project code of its own.
type Key struct {
	Session string
	Work    string
}

// Description is how a piece of work is named in a comment.
func (k Key) Description() string {
	if k.Work == "" {
		return k.Session
	}
	return k.Session + " · " + k.Work
}

// Line is the time going to one project code on a day, what it was spent on,
// and what of it was moved from or to another day.
type Line struct {
	Code     string
	Time     time.Duration
	Recorded time.Duration
	Internal bool
	comment  string
}

// Comment names the work a line's time went on, the longest first, and where
// any of it was moved from or to.
func (l Line) Comment() string { return l.comment }

// Day is one weekday's lines.
type Day struct {
	Date     record.Date
	Lines    []Line
	Recorded time.Duration
}

// Total is the time a day's lines add up to.
func (d Day) Total() time.Duration {
	var total time.Duration
	for _, l := range d.Lines {
		total += l.Time
	}
	return total
}

// Work is a day's counted time on each piece of work, in the order it was first
// worked on.
type Work struct {
	Date  record.Date
	Spent map[Key]time.Duration
	Order []Key
}

func weekend(day time.Time) bool {
	return day.Weekday() == time.Saturday || day.Weekday() == time.Sunday
}

// Gather takes the days with any time counted, and what it went on.
func Gather(days []sheet.Day) []Work {
	var out []Work
	for _, d := range days {
		w := Work{Date: d.Date, Spent: map[Key]time.Duration{}}
		for _, e := range d.Entries {
			if !e.Counted() {
				continue
			}
			k := Key{Session: e.Session, Work: e.Context}
			if _, ok := w.Spent[k]; !ok {
				w.Order = append(w.Order, k)
			}
			w.Spent[k] += e.Duration()
		}
		if len(w.Order) > 0 {
			out = append(out, w)
		}
	}
	return out
}

// Keys is every piece of work across the days that needs a code of its own,
// which is all but Internal's, by session and then the longest first.
func Keys(work []Work) []Key {
	spent := map[Key]time.Duration{}
	var keys []Key
	for _, w := range work {
		for _, k := range w.Order {
			if IsInternal(k.Session) {
				continue
			}
			if _, ok := spent[k]; !ok {
				keys = append(keys, k)
			}
			spent[k] += w.Spent[k]
		}
	}
	sort.SliceStable(keys, func(i, j int) bool {
		if keys[i].Session != keys[j].Session {
			return strings.ToLower(keys[i].Session) < strings.ToLower(keys[j].Session)
		}
		return spent[keys[i]] > spent[keys[j]]
	})
	return keys
}

// Plan lays out each ISO week on its weekdays. Project work stays on its weekday,
// up to the day's length; the weekend's, and any beyond the length, fill the room
// left on the week's weekdays, the earliest first. Internal, and any session part
// of it, has what room is left. Each piece of work's time in the week is what was
// recorded, to the minute, so when the work is more than the weekdays hold, every
// day runs over alike. A week of only a weekend has nowhere to go, and is given
// back as left out.
func Plan(work []Work, codes Codes, length time.Duration) (days []Day, left []Work) {
	for start := 0; start < len(work); {
		end := start
		for end < len(work) && sameWeek(work[start].Date, work[end].Date) {
			end++
		}
		planned, ok := planWeek(work[start:end], codes, int(length/time.Minute))
		if !ok {
			left = append(left, work[start:end]...)
		}
		days = append(days, planned...)
		start = end
	}
	return days, left
}

func sameWeek(a, b time.Time) bool {
	ay, aw := a.ISOWeek()
	by, bw := b.ISOWeek()
	return ay == by && aw == bw
}

// move is time moved from one day to another
type move struct {
	key      Key
	minutes  int
	from, to record.Date
}

const dayForm = "Mon 02/01"

func planWeek(week []Work, codes Codes, length int) ([]Day, bool) {
	minutes := wholeMinutes(week)
	var weekdays []int
	fixed := 0
	for i, w := range week {
		if !weekend(w.Date) {
			weekdays = append(weekdays, i)
		}
		for k, m := range minutes[i] {
			if !codes.Flexible(k.Session) {
				fixed += m
			}
		}
	}
	if len(weekdays) == 0 {
		return nil, false
	}
	limit := max(length, (fixed+len(weekdays)-1)/len(weekdays))

	// what each day keeps of its own project work, and what goes into the pool
	kept := make([]map[Key]int, len(week))
	var pool []move
	for i, w := range week {
		kept[i] = map[Key]int{}
		var own []Key
		for _, k := range w.Order {
			if !codes.Flexible(k.Session) && minutes[i][k] > 0 {
				own = append(own, k)
				kept[i][k] = minutes[i][k]
			}
		}
		if weekend(w.Date) {
			for _, k := range own {
				pool = append(pool, move{key: k, minutes: kept[i][k], from: w.Date})
			}
			kept[i] = nil
			continue
		}
		// the longest work gives up what runs over, as it has the most to spare
		sort.SliceStable(own, func(a, b int) bool { return kept[i][own[a]] > kept[i][own[b]] })
		over := sum(kept[i]) - limit
		for _, k := range own {
			if over <= 0 {
				break
			}
			give := min(over, kept[i][k])
			kept[i][k] -= give
			over -= give
			pool = append(pool, move{key: k, minutes: give, from: w.Date})
		}
	}
	sort.SliceStable(pool, func(a, b int) bool { return pool[a].from.Before(pool[b].from) })

	var moves []move
	for _, i := range weekdays {
		room := limit - sum(kept[i])
		for p := range pool {
			if room <= 0 {
				break
			}
			give := min(room, pool[p].minutes)
			if give == 0 {
				continue
			}
			pool[p].minutes -= give
			room -= give
			kept[i][pool[p].key] += give
			moves = append(moves, move{key: pool[p].key, minutes: give, from: pool[p].from, to: week[i].Date})
		}
	}

	days := make([]Day, 0, len(weekdays))
	for _, i := range weekdays {
		days = append(days, planDay(week[i], minutes[i], kept[i], moves, codes, length))
	}
	return days, true
}

// wholeMinutes rounds each piece of work's time on each day to minutes, so that
// its time across the week is its recorded time to the nearest minute
func wholeMinutes(week []Work) []map[Key]int {
	out := make([]map[Key]int, len(week))
	type part struct {
		day  int
		rest time.Duration
	}
	parts := map[Key][]part{}
	var keys []Key
	totals := map[Key]time.Duration{}
	for i, w := range week {
		out[i] = map[Key]int{}
		for _, k := range w.Order {
			if _, ok := totals[k]; !ok {
				keys = append(keys, k)
			}
			spent := w.Spent[k]
			totals[k] += spent
			out[i][k] = int(spent / time.Minute)
			parts[k] = append(parts[k], part{i, spent % time.Minute})
		}
	}
	for _, k := range keys {
		short := int(totals[k].Round(time.Minute)/time.Minute) - func() int {
			n := 0
			for i := range out {
				n += out[i][k]
			}
			return n
		}()
		ps := parts[k]
		sort.SliceStable(ps, func(a, b int) bool { return ps[a].rest > ps[b].rest })
		for j := 0; j < short && j < len(ps); j++ {
			out[ps[j].day][k]++
		}
	}
	return out
}

func sum(m map[Key]int) int {
	n := 0
	for _, v := range m {
		n += v
	}
	return n
}

func planDay(w Work, recorded, kept map[Key]int, moves []move, codes Codes, length int) Day {
	day := Day{Date: w.Date}
	byCode := map[string]int{}
	works := map[string][]Key{}
	line := func(code string, internal bool) *Line {
		i, ok := byCode[code]
		if !ok {
			i = len(day.Lines)
			byCode[code] = i
			day.Lines = append(day.Lines, Line{Code: code})
		}
		day.Lines[i].Internal = day.Lines[i].Internal || internal
		return &day.Lines[i]
	}

	var flexible []Key
	var keys []Key
	for _, k := range w.Order {
		day.Recorded += time.Duration(recorded[k]) * time.Minute
		if codes.Flexible(k.Session) {
			flexible = append(flexible, k)
			continue
		}
		keys = append(keys, k)
	}
	for k := range kept {
		if _, ok := recorded[k]; !ok {
			keys = append(keys, k)
		}
	}
	sort.SliceStable(keys, func(a, b int) bool {
		if kept[keys[a]] != kept[keys[b]] {
			return kept[keys[a]] > kept[keys[b]]
		}
		return keys[a].Description() < keys[b].Description()
	})

	used := 0
	for _, k := range keys {
		if kept[k] == 0 {
			continue
		}
		used += kept[k]
		l := line(codes.Code(k), false)
		l.Time += time.Duration(kept[k]) * time.Minute
		l.Recorded += time.Duration(recorded[k]) * time.Minute
		works[l.Code] = append(works[l.Code], k)
	}
	comments := map[string][]string{}
	for _, l := range day.Lines {
		for _, k := range works[l.Code] {
			comments[l.Code] = append(comments[l.Code], k.Description()+notes(k, w.Date, moves))
		}
	}

	if room := length - used; room > 0 {
		sort.SliceStable(flexible, func(a, b int) bool { return recorded[flexible[a]] > recorded[flexible[b]] })
		l := line(codes.Internal, true)
		l.Time += time.Duration(room) * time.Minute
		names := make([]string, len(flexible))
		for i, k := range flexible {
			names[i] = k.Description()
			l.Recorded += time.Duration(recorded[k]) * time.Minute
		}
		if len(names) == 0 {
			names = []string{Internal}
		}
		comments[l.Code] = append(comments[l.Code], names...)
	}
	for i := range day.Lines {
		day.Lines[i].comment = strings.Join(comments[day.Lines[i].Code], "; ")
	}
	sort.SliceStable(day.Lines, func(i, j int) bool {
		if day.Lines[i].Internal != day.Lines[j].Internal {
			return !day.Lines[i].Internal
		}
		return day.Lines[i].Time > day.Lines[j].Time
	})
	return day
}

// notes says what of a piece of work's time on a day came from another day, or
// went to one
func notes(k Key, day record.Date, moves []move) string {
	var in, out []string
	for _, m := range moves {
		if m.key != k || m.minutes == 0 {
			continue
		}
		if m.to.Equal(day) {
			in = append(in, fmt.Sprintf("+%s from %s", sheet.Hours(time.Duration(m.minutes)*time.Minute), m.from.Format(dayForm)))
		}
		if m.from.Equal(day) {
			out = append(out, fmt.Sprintf("%s moved to %s", sheet.Hours(time.Duration(m.minutes)*time.Minute), m.to.Format(dayForm)))
		}
	}
	if all := append(in, out...); len(all) > 0 {
		return " (" + strings.Join(all, ", ") + ")"
	}
	return ""
}
