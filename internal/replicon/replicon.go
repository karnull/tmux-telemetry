// Package replicon talks to Replicon's web services: finding the company's
// server, the user, and their timesheets, and saving time to them.
package replicon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Discovery finds which of Replicon's servers holds a company's data.
const Discovery = "https://global.replicon.com/DiscoveryService1.svc/"

// Client calls Replicon on behalf of one user, with an access token they made.
type Client struct {
	// Services is the company's services root, such as https://na3.replicon.com/Company/services/
	Services string
	Token    string
	HTTP     *http.Client
}

// Error is a fault Replicon reported.
type Error struct {
	Operation string
	Type      string
	Text      string
	Status    int
}

func (e *Error) Error() string {
	text := e.Text
	if text == "" {
		text = fmt.Sprintf("status %d", e.Status)
	}
	if e.Type != "" {
		text += " (" + e.Type + ")"
	}
	return "replicon " + e.Operation + ": " + text
}

// Unauthorised says whether Replicon turned the access token away.
func (e *Error) Unauthorised() bool {
	return e.Status == http.StatusUnauthorized || strings.Contains(e.Type, "AccessToken") || strings.Contains(e.Type, "Authentication")
}

// call posts a request to an operation, such as TimesheetService1.svc/GetStandardTimesheet2,
// and reads its result, which Replicon wraps as d
func (c Client) call(ctx context.Context, root, operation string, request, result any) error {
	// a request kept to be sent again goes exactly as it was kept
	body, raw := request.(json.RawMessage)
	if !raw {
		var err error
		if body, err = json.Marshal(request); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(root, "/")+"/"+operation, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Token)
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: time.Minute}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("replicon %s: %w", operation, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return fmt.Errorf("replicon %s: %w", operation, err)
	}

	var reply struct {
		D     json.RawMessage `json:"d"`
		Error *struct {
			Type    string `json:"type"`
			Reason  string `json:"reason"`
			Details struct {
				DisplayText string `json:"displayText"`
			} `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(data, &reply); err != nil || resp.StatusCode >= 300 || reply.Error != nil {
		fault := &Error{Operation: operation, Status: resp.StatusCode}
		if reply.Error != nil {
			fault.Type, fault.Text = reply.Error.Type, reply.Error.Details.DisplayText
			if fault.Text == "" {
				fault.Text = reply.Error.Reason
			}
		}
		if err != nil && fault.Text == "" {
			fault.Text = fmt.Sprintf("status %d, and a reply that isn't JSON", resp.StatusCode)
		}
		return fault
	}
	if result == nil {
		return nil
	}
	// the discovery service answers without the d around it
	if reply.D == nil {
		return json.Unmarshal(data, result)
	}
	return json.Unmarshal(reply.D, result)
}

// FindServices asks Replicon which server holds the token's company, and gives
// its services root.
func (c Client) FindServices(ctx context.Context, discovery string) (string, error) {
	var found struct {
		ApplicationRootURL string `json:"applicationRootUrl"`
	}
	if err := c.call(ctx, discovery, "GetMyTenantEndpointDetails", struct{}{}, &found); err != nil {
		return "", err
	}
	if found.ApplicationRootURL == "" {
		return "", errors.New("replicon didn't say which server holds the company")
	}
	return strings.TrimSuffix(found.ApplicationRootURL, "/") + "/services/", nil
}

// Reference names something Replicon holds.
type Reference struct {
	URI         string `json:"uri,omitempty"`
	Name        string `json:"name,omitempty"`
	Code        string `json:"code,omitempty"`
	DisplayText string `json:"displayText,omitempty"`
}

// User is the user with a login name.
func (c Client) User(ctx context.Context, login string) (Reference, error) {
	var user Reference
	err := c.call(ctx, c.Services, "UserService1.svc/GetUser2", map[string]any{"user": map[string]string{"loginName": login}}, &user)
	if err == nil && user.URI == "" {
		err = fmt.Errorf("replicon has no user who logs in as %q", login)
	}
	return user, err
}

// Date is a day as Replicon writes it.
type Date struct {
	Year  int `json:"year"`
	Month int `json:"month"`
	Day   int `json:"day"`
}

// DateOf is the day a time falls on.
func DateOf(t time.Time) Date { return Date{t.Year(), int(t.Month()), t.Day()} }

// Time is the date as midnight UTC, as timesheet holds days.
func (d Date) Time() time.Time {
	return time.Date(d.Year, time.Month(d.Month), d.Day, 0, 0, 0, 0, time.UTC)
}

// TimesheetFor is the timesheet holding a user's day, made if there isn't one yet.
func (c Client) TimesheetFor(ctx context.Context, user string, day Date) (Reference, error) {
	var found struct {
		Timesheet Reference `json:"timesheet"`
		Format    string    `json:"timesheetFormat"`
	}
	err := c.call(ctx, c.Services, "TimesheetService1.svc/GetTimesheetForDate2", map[string]any{
		"userUri":               user,
		"date":                  day,
		"timesheetGetOptionUri": "urn:replicon:timesheet-get-option:create-timesheet-if-necessary",
	}, &found)
	if err == nil && found.Timesheet.URI == "" {
		err = fmt.Errorf("replicon has no timesheet for %04d-%02d-%02d", day.Year, day.Month, day.Day)
	}
	return found.Timesheet, err
}

// Timesheet reads a timesheet, row by row.
func (c Client) Timesheet(ctx context.Context, uri string) (Timesheet, error) {
	var sheet Timesheet
	err := c.call(ctx, c.Services, "TimesheetService1.svc/GetStandardTimesheet2", map[string]string{"timesheetUri": uri}, &sheet)
	return sheet, err
}

// Put saves a whole timesheet, as Put builds it.
func (c Client) Put(ctx context.Context, request json.RawMessage) error {
	return c.call(ctx, c.Services, "TimesheetService1.svc/PutStandardTimesheet2", request, nil)
}
