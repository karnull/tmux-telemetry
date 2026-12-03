package replicon

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fake answers operations by name, and notes each request it was sent
type fake struct {
	answers  map[string]string
	requests map[string]string
}

func (f *fake) server(t *testing.T) *httptest.Server {
	t.Helper()
	f.requests = map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"error":{"type":"InvalidAccessTokenError1","details":{"displayText":"Not authenticated"}}}`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		op := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		f.requests[op] = string(body)
		answer, ok := f.answers[op]
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			io.WriteString(w, `{"error":{"type":"OperationFailedError1","reason":"no such operation"}}`)
			return
		}
		io.WriteString(w, answer)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestClient(t *testing.T) {
	f := &fake{answers: map[string]string{
		"GetMyTenantEndpointDetails": `{"applicationRootUrl":"https://na9.replicon.com/Orchard/"}`,
		"GetUser2":                   `{"d":{"uri":"urn:replicon-tenant:1:user:7","displayText":"Pat"}}`,
		"GetTimesheetForDate2":       `{"d":{"timesheet":{"uri":"urn:replicon-tenant:1:timesheet:42"},"timesheetFormat":"standard"}}`,
	}}
	srv := f.server(t)
	ctx := context.Background()
	c := Client{Services: srv.URL + "/services/", Token: "secret"}

	if root, err := c.FindServices(ctx, srv.URL+"/DiscoveryService1.svc/"); err != nil || root != "https://na9.replicon.com/Orchard/services/" {
		t.Errorf("services root %q, %v", root, err)
	}
	if user, err := c.User(ctx, "pat"); err != nil || user.URI != "urn:replicon-tenant:1:user:7" || f.requests["GetUser2"] != `{"user":{"loginName":"pat"}}` {
		t.Errorf("user %+v, %v, asked %s", user, err, f.requests["GetUser2"])
	}
	sheet, err := c.TimesheetFor(ctx, "urn:user", DateOf(time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC)))
	if err != nil || sheet.URI != "urn:replicon-tenant:1:timesheet:42" || !strings.Contains(f.requests["GetTimesheetForDate2"], `"date":{"year":2026,"month":11,"day":9}`) {
		t.Errorf("timesheet %+v, %v, asked %s", sheet, err, f.requests["GetTimesheetForDate2"])
	}

	var fault *Error
	if err := c.Put(ctx, json.RawMessage(`{}`)); !errors.As(err, &fault) || fault.Text != "no such operation" || fault.Unauthorised() {
		t.Errorf("a fault: %v", err)
	}
	c.Token = "wrong"
	if _, err := c.User(ctx, "pat"); !errors.As(err, &fault) || !fault.Unauthorised() || !strings.Contains(err.Error(), "Not authenticated") {
		t.Errorf("a bad token: %v", err)
	}
}

const existing = `{
  "uri": "urn:timesheet:42",
  "dateRange": {"startDate": {"year": 2026, "month": 11, "day": 9}, "endDate": {"year": 2026, "month": 11, "day": 15}},
  "customFields": [{"customField": {"uri": "urn:field:location"}, "text": "Hobart"}],
  "rows": [
    {"uri": "urn:row:1", "project": {"uri": "urn:project:orc", "code": "ORC"}, "task": null,
     "cells": [
       {"date": {"year": 2026, "month": 11, "day": 9}, "duration": {"hours": 2, "minutes": 0}, "comments": "old"},
       {"date": {"year": 2026, "month": 11, "day": 11}, "duration": {"hours": 1, "minutes": 30}, "comments": "kept"}
     ]},
    {"uri": "urn:row:2", "project": {"uri": "urn:project:leave", "code": "LEAVE"},
     "customFieldValues": [{"customField": {"uri": "urn:field:kind"}, "dropDownOption": "urn:option:annual"}],
     "cells": [{"date": {"year": 2026, "month": 11, "day": 9}, "duration": {"hours": 4, "minutes": 0}, "comments": "dentist"}]},
    {"uri": "urn:row:3", "project": {"uri": "urn:project:orc", "code": "ORC"}, "task": {"uri": "urn:task:review"},
     "cells": [{"date": {"year": 2026, "month": 11, "day": 9}, "duration": {"hours": 1, "minutes": 0}, "comments": "a task"}]}
  ]
}`

func TestPutReplacesOnlyItsOwnDays(t *testing.T) {
	var sheet Timesheet
	if err := json.Unmarshal([]byte(existing), &sheet); err != nil {
		t.Fatal(err)
	}
	monday := time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC)
	if !sheet.Holds(monday) || sheet.Holds(monday.AddDate(0, 0, 7)) {
		t.Error("the timesheet holds the 9th to the 15th")
	}

	request := Put(sheet, []Entry{
		{Day: monday, Code: "ORC", Time: 5*time.Hour + 30*time.Minute, Comment: "orchard · feature/pruning"},
		{Day: monday, Code: "INT", Time: 2*time.Hour + 30*time.Minute, Comment: "Internal"},
	})
	var put struct {
		Timesheet struct {
			Target       map[string]string `json:"target"`
			CustomFields []map[string]any  `json:"customFields"`
			Rows         []struct {
				Target            map[string]string `json:"target"`
				Project           map[string]string `json:"project"`
				Task              map[string]string `json:"task"`
				CustomFieldValues []map[string]any  `json:"customFieldValues"`
				Cells             []struct {
					Date     Date     `json:"date"`
					Duration Duration `json:"duration"`
					Comments string   `json:"comments"`
				} `json:"cells"`
			} `json:"rows"`
		} `json:"timesheet"`
	}
	if err := json.Unmarshal(request, &put); err != nil {
		t.Fatalf("%v\n%s", err, request)
	}
	ts := put.Timesheet
	if ts.Target["uri"] != "urn:timesheet:42" || len(ts.CustomFields) != 1 || ts.CustomFields[0]["text"] != "Hobart" {
		t.Errorf("the timesheet's own fields should be kept: %+v", ts)
	}
	if len(ts.Rows) != 4 {
		t.Fatalf("want the three rows read and one for INT, got %d:\n%s", len(ts.Rows), request)
	}

	orc := ts.Rows[0]
	if orc.Target["uri"] != "urn:row:1" || len(orc.Cells) != 2 || orc.Cells[0].Comments != "kept" ||
		orc.Cells[1].Duration != (Duration{Hours: 5, Minutes: 30}) || orc.Cells[1].Comments != "orchard · feature/pruning" {
		t.Errorf("ORC should keep Wednesday and have Monday replaced: %+v", orc)
	}
	leave := ts.Rows[1]
	if len(leave.Cells) != 1 || leave.Cells[0].Comments != "dentist" || leave.CustomFieldValues[0]["dropDownOption"].(map[string]any)["uri"] != "urn:option:annual" {
		t.Errorf("a row of another code should be left as it was: %+v", leave)
	}
	if task := ts.Rows[2]; task.Task["uri"] != "urn:task:review" || len(task.Cells) != 1 {
		t.Errorf("a task in ORC isn't timesheet's to change: %+v", task)
	}
	if added := ts.Rows[3]; added.Project["code"] != "INT" || added.Target != nil || len(added.Cells) != 1 || added.Cells[0].Duration != (Duration{Hours: 2, Minutes: 30}) {
		t.Errorf("INT should be a new row by its code: %+v", added)
	}
}
