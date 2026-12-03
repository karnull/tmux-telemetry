package replicon

import (
	"encoding/json"
	"time"
)

// Duration is a cell's time as Replicon writes it.
type Duration struct {
	Hours   int `json:"hours"`
	Minutes int `json:"minutes"`
	Seconds int `json:"seconds,omitempty"`
}

// DurationOf is a time in whole minutes, as Replicon takes it.
func DurationOf(d time.Duration) Duration {
	minutes := int(d.Round(time.Minute) / time.Minute)
	return Duration{Hours: minutes / 60, Minutes: minutes % 60}
}

// Length is the time a cell holds.
func (d Duration) Length() time.Duration {
	return time.Duration(d.Hours)*time.Hour + time.Duration(d.Minutes)*time.Minute + time.Duration(d.Seconds)*time.Second
}

// CustomField is a custom field's value, read from a timesheet; it is written
// back as it was read, so saving a timesheet keeps what timesheet doesn't know
type CustomField struct {
	Field struct {
		URI string `json:"uri"`
	} `json:"customField"`
	Text           *string  `json:"text"`
	Date           *Date    `json:"date"`
	DropDownOption *string  `json:"dropDownOption"`
	Number         *float64 `json:"number"`
}

func (f CustomField) parameter() map[string]any {
	p := map[string]any{"customField": map[string]string{"uri": f.Field.URI}}
	if f.Text != nil {
		p["text"] = *f.Text
	}
	if f.Date != nil {
		p["date"] = *f.Date
	}
	if f.DropDownOption != nil {
		p["dropDownOption"] = map[string]string{"uri": *f.DropDownOption}
	}
	if f.Number != nil {
		p["number"] = *f.Number
	}
	return p
}

func parameters(fields []CustomField) []map[string]any {
	out := make([]map[string]any, len(fields))
	for i, f := range fields {
		out[i] = f.parameter()
	}
	return out
}

// Cell is a row's time on one day.
type Cell struct {
	Date         Date          `json:"date"`
	Duration     Duration      `json:"duration"`
	Comments     string        `json:"comments"`
	CustomFields []CustomField `json:"customFieldValues"`
}

// Row is a project, or a task in it, and its time on each day of the timesheet.
type Row struct {
	URI          string        `json:"uri"`
	Project      *Reference    `json:"project"`
	Task         *Reference    `json:"task"`
	BillingRate  *Reference    `json:"billingRate"`
	Activity     *Reference    `json:"activity"`
	CustomFields []CustomField `json:"customFieldValues"`
	Cells        []Cell        `json:"cells"`
}

// Timesheet is one of a user's timesheets, as GetStandardTimesheet2 reads it.
type Timesheet struct {
	URI       string `json:"uri"`
	DateRange struct {
		StartDate Date `json:"startDate"`
		EndDate   Date `json:"endDate"`
	} `json:"dateRange"`
	CustomFields []CustomField `json:"customFields"`
	Rows         []Row         `json:"rows"`
}

// Holds says whether a day is in the timesheet's period.
func (t Timesheet) Holds(day time.Time) bool {
	return !day.Before(t.DateRange.StartDate.Time()) && !day.After(t.DateRange.EndDate.Time())
}

// Entry is the time going to a project code on a day, and what it went on.
type Entry struct {
	Day     time.Time
	Code    string
	Time    time.Duration
	Comment string
}

// Put is the request that saves a timesheet as it was read, with the days
// entries are given for replaced in the rows for their codes. Every other row,
// and every other day, is left as it was.
func Put(sheet Timesheet, entries []Entry) json.RawMessage {
	days := map[Date]bool{}
	codes := map[string]bool{}
	for _, e := range entries {
		days[DateOf(e.Day)] = true
		codes[e.Code] = true
	}

	var rows []map[string]any
	rowFor := map[string]int{}
	for _, r := range sheet.Rows {
		ours := r.Project != nil && codes[r.Project.Code] && r.Task == nil
		var cells []map[string]any
		for _, c := range r.Cells {
			if ours && days[c.Date] {
				continue
			}
			cells = append(cells, cell(c.Date, c.Duration, c.Comments, parameters(c.CustomFields)))
		}
		row := map[string]any{"target": map[string]string{"uri": r.URI}, "cells": cells, "customFieldValues": parameters(r.CustomFields)}
		for name, ref := range map[string]*Reference{"project": r.Project, "task": r.Task, "billingRate": r.BillingRate, "activity": r.Activity} {
			if ref != nil && ref.URI != "" {
				row[name] = map[string]string{"uri": ref.URI}
			}
		}
		if ours {
			if _, seen := rowFor[r.Project.Code]; !seen {
				rowFor[r.Project.Code] = len(rows)
			}
		}
		rows = append(rows, row)
	}

	for _, e := range entries {
		i, ok := rowFor[e.Code]
		if !ok {
			i = len(rows)
			rowFor[e.Code] = i
			rows = append(rows, map[string]any{"project": map[string]string{"code": e.Code}, "cells": []map[string]any{}})
		}
		rows[i]["cells"] = append(rows[i]["cells"].([]map[string]any), cell(DateOf(e.Day), DurationOf(e.Time), e.Comment, nil))
	}

	for i := range rows {
		if rows[i]["cells"] == nil {
			rows[i]["cells"] = []map[string]any{}
		}
	}
	timesheet := map[string]any{
		"target":       map[string]string{"uri": sheet.URI},
		"customFields": parameters(sheet.CustomFields),
		"rows":         rows,
	}
	request, _ := json.MarshalIndent(map[string]any{"timesheet": timesheet}, "", "  ")
	return request
}

func cell(day Date, d Duration, comments string, fields []map[string]any) map[string]any {
	c := map[string]any{"date": day, "duration": d, "comments": comments}
	if len(fields) > 0 {
		c["customFieldValues"] = fields
	}
	return c
}
