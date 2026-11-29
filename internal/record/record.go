// Package record reads the CSV files tmux-telemetry writes: one for the current
// week, one for each year before it, and one for each month from older versions.
package record

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"time"
)

// Event is what a record marks: focus moving to a session, tmux detached, a
// lunch break, time away from the keyboard, or a quiet spell nobody has yet said
// where it went.
type Event int

const (
	Focus Event = iota
	Away
	Lunch
	AFK
	Idle
	// Topic names what a meeting begun at its time was about, written once it ends
	Topic
)

// Record is one row: the focused session and its branch or folder at a moment.
type Record struct {
	Time    time.Time
	Event   Event
	Session string
	Context string
}

// Date is a calendar day, held as midnight UTC so days compare without time zones.
type Date = time.Time

// DateOf is the day a moment falls on, by the clock it was recorded with.
func DateOf(t time.Time) Date {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// Dir is where tmux-telemetry keeps its records.
func Dir() string {
	if dir := os.Getenv("TELEMETRY_DIR"); dir != "" {
		return dir
	}
	if state := os.Getenv("XDG_STATE_HOME"); state != "" {
		return filepath.Join(state, "telemetry")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".local", "state", "telemetry")
	}
	return filepath.Join(home, ".local", "state", "telemetry")
}

// Result holds the records read, and how many rows were skipped as unreadable.
type Result struct {
	Records []Record
	Skipped int
}

// Parse reads one month's CSV. Rows that don't parse, such as one cut short by a
// crash, are counted and skipped rather than failing the whole month.
func Parse(r io.Reader) (Result, error) {
	reader := csv.NewReader(r)
	reader.FieldsPerRecord = -1
	reader.ReuseRecord = true

	var result Result
	for {
		row, err := reader.Read()
		if errors.Is(err, io.EOF) {
			return result, nil
		}
		var parseErr *csv.ParseError
		if errors.As(err, &parseErr) {
			result.Skipped++
			continue
		}
		if err != nil {
			return result, err
		}

		// concurrent writers can each add a header to a new month
		if row[0] == "timestamp" {
			continue
		}
		rec, ok := parseRow(row)
		if !ok {
			result.Skipped++
			continue
		}
		result.Records = append(result.Records, rec)
	}
}

func parseRow(row []string) (Record, bool) {
	if len(row) != 4 {
		return Record{}, false
	}
	t, err := time.Parse(time.RFC3339, row[0])
	if err != nil {
		return Record{}, false
	}

	rec := Record{Time: t, Session: row[2], Context: row[3]}
	switch row[1] {
	case "focus":
		if rec.Session == "" {
			return Record{}, false
		}
	case "away":
		rec.Event = Away
		rec.Session, rec.Context = "", ""
	case "lunch":
		rec.Event = Lunch
		rec.Session, rec.Context = "", ""
	case "afk":
		rec.Event = AFK
		rec.Session, rec.Context = "", ""
	case "idle":
		rec.Event = Idle
		rec.Session, rec.Context = "", ""
	case "topic":
		rec.Event = Topic
		if rec.Session == "" || rec.Context == "" {
			return Record{}, false
		}
	default:
		return Record{}, false
	}
	return rec, true
}

// files lists the record files that can hold the days from first to last: the
// week's, any a roll cut short left behind, each year's, and each month's as
// older versions kept them.
func files(dir string, first, last Date) []string {
	paths := []string{filepath.Join(dir, "week.csv")}
	rolling, _ := filepath.Glob(filepath.Join(dir, ".rolling.*.csv"))
	paths = append(paths, rolling...)
	for year := first.Year(); year <= last.Year(); year++ {
		paths = append(paths, filepath.Join(dir, strconv.Itoa(year)+".csv"))
	}
	// a day's records sit in its own month's file, whatever the offset
	for month := time.Date(first.Year(), first.Month(), 1, 0, 0, 0, 0, time.UTC); !month.After(last); month = month.AddDate(0, 1, 0) {
		paths = append(paths, filepath.Join(dir, month.Format("2006-01")+".csv"))
	}
	return paths
}

// Load reads every record on the days from first to last, inclusive, in time
// order. A record can be read twice while a roll is under way, so a repeat of the
// one before it at the same moment is left out, as it changes nothing.
func Load(dir string, first, last Date) (Result, error) {
	return read(files(dir, first, last), func(rec Record) bool {
		day := DateOf(rec.Time)
		return !day.Before(first) && !day.After(last)
	})
}

// recordFile matches the names the plugin gives record files, and no others,
// so an export saved beside them isn't read as records
var recordFile = regexp.MustCompile(`^(week|\.rolling\..*|\d{4}|\d{4}-\d{2})\.csv$`)

// All reads every record kept, in time order, as Load does for a period.
func All(dir string) (Result, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return Result{}, nil
	}
	if err != nil {
		return Result{}, err
	}
	var paths []string
	for _, e := range entries {
		if !e.IsDir() && recordFile.MatchString(e.Name()) {
			paths = append(paths, filepath.Join(dir, e.Name()))
		}
	}
	return read(paths, func(Record) bool { return true })
}

func read(paths []string, keep func(Record) bool) (Result, error) {
	var result Result
	for _, path := range paths {
		file, err := os.Open(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return result, err
		}
		got, err := Parse(file)
		file.Close()
		if err != nil {
			return result, fmt.Errorf("%s: %w", path, err)
		}

		result.Skipped += got.Skipped
		for _, rec := range got.Records {
			if keep(rec) {
				result.Records = append(result.Records, rec)
			}
		}
	}

	sort.SliceStable(result.Records, func(i, j int) bool {
		return result.Records[i].Time.Before(result.Records[j].Time)
	})
	result.Records = slices.CompactFunc(result.Records, func(a, b Record) bool {
		return a.Time.Equal(b.Time) && a.Event == b.Event && a.Session == b.Session && a.Context == b.Context
	})
	return result, nil
}
