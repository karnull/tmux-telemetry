package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// replicon is a stand-in for Replicon, which takes one token and holds one
// timesheet, the week of the 9th, and notes what was put
type fakeReplicon struct {
	token  string
	refuse bool
	puts   []string
	calls  []string
}

func (f *fakeReplicon) start(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		op := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		f.calls = append(f.calls, op)
		if r.Header.Get("Authorization") != "Bearer "+f.token {
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"error":{"type":"InvalidAccessTokenError1","details":{"displayText":"Not authenticated"}}}`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		switch op {
		case "GetUser2":
			io.WriteString(w, `{"d":{"uri":"urn:user:7"}}`)
		case "GetTimesheetForDate2":
			io.WriteString(w, `{"d":{"timesheet":{"uri":"urn:timesheet:42"}}}`)
		case "GetStandardTimesheet2":
			io.WriteString(w, `{"d":{"uri":"urn:timesheet:42","dateRange":{"startDate":{"year":2026,"month":11,"day":9},"endDate":{"year":2026,"month":11,"day":15}},"rows":[]}}`)
		case "PutStandardTimesheet2":
			if f.refuse {
				w.WriteHeader(http.StatusInternalServerError)
				io.WriteString(w, `{"error":{"type":"ValidationError1","details":{"displayText":"Project GAME-999 not found"}}}`)
				return
			}
			f.puts = append(f.puts, string(body))
			io.WriteString(w, `{"d":{"timesheet":{"uri":"urn:timesheet:42"}}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// uploadDir holds a week of records with Internal and a Saturday, and an
// account pointing at the stand-in
func uploadDir(t *testing.T, services string) string {
	t.Helper()
	dir := t.TempDir()
	body := records +
		"2026-11-10T15:01:00+11:00,focus,Internal,standup\n" +
		"2026-11-10T15:31:00+11:00,focus,Internal,standup\n" +
		"2026-11-14T10:00:00+11:00,focus,Roblox,weekend\n" +
		"2026-11-14T12:00:00+11:00,focus,Roblox,weekend\n"
	if err := os.WriteFile(filepath.Join(dir, "2026-11.csv"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if services != "" {
		os.MkdirAll(filepath.Join(dir, "replicon"), 0o755)
		account := `{"login":"pat","services":"` + services + `/services/"}`
		if err := os.WriteFile(filepath.Join(dir, "replicon", "account.json"), []byte(account), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

type putRequest struct {
	Timesheet struct {
		Rows []struct {
			Project map[string]string `json:"project"`
			Cells   []struct {
				Date     struct{ Day int }            `json:"date"`
				Duration struct{ Hours, Minutes int } `json:"duration"`
				Comments string                       `json:"comments"`
			} `json:"cells"`
		} `json:"rows"`
	} `json:"timesheet"`
}

func rows(t *testing.T, put string) map[string]string {
	t.Helper()
	var req putRequest
	if err := json.Unmarshal([]byte(put), &req); err != nil {
		t.Fatalf("%v\n%s", err, put)
	}
	out := map[string]string{}
	for _, r := range req.Timesheet.Rows {
		for _, c := range r.Cells {
			out[r.Project["code"]] += strings.TrimSpace(strings.Join([]string{
				itoa(c.Date.Day), itoa(c.Duration.Hours) + ":" + pad2(c.Duration.Minutes), c.Comments}, " "))
		}
	}
	return out
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }
func pad2(n int) string {
	if n < 10 {
		return "0" + itoa(n)
	}
	return itoa(n)
}

func TestUploadAsksForCodesAndSends(t *testing.T) {
	f := &fakeReplicon{token: "secret"}
	dir := uploadDir(t, f.start(t).URL)
	vars := map[string]string{"REPLICON_TOKEN": "secret"}

	// Internal, then Minecraft work by work, then Roblox as a whole, then yes
	out, stderr, err := executeIn(t, dir, "ADMIN\nGAME-1\nRBX --all\ny\n", vars, "upload", "-cw")
	if err != nil {
		t.Fatalf("%v\n%s%s", err, out, stderr)
	}
	for _, want := range []string{"Saturday 14/11 has 2:00 recorded; its project work moves to the weekdays", "Minecraft, 1 piece(s) of work, 1:29",
		"chore/get-started, 1:29:", "Tue 10/11", "Saved 3 entr(ies) to the timesheet for 09/11 - 15/11/2026"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if len(f.puts) != 1 {
		t.Fatalf("want one put, got %d", len(f.puts))
	}
	// 3:50 and 1:29 recorded, Saturday's 2:00 moved in, and Internal's 0:30 topped up to 0:41
	got := rows(t, f.puts[0])
	want := map[string]string{"RBX": "10 5:50 Roblox · release-1.0; Roblox · weekend (+2:00 from Sat 14/11)",
		"GAME-1": "10 1:29 Minecraft · chore/get-started", "ADMIN": "10 0:41 Internal · standup"}
	for code, cell := range want {
		if got[code] != cell {
			t.Errorf("%s: got %q, want %q", code, got[code], cell)
		}
	}
	if kept, _ := filepath.Glob(filepath.Join(dir, "temp", "*")); len(kept) != 0 {
		t.Errorf("an accepted request should be removed: %v", kept)
	}

	// the codes are kept, so --yes asks nothing
	if out, _, err := executeIn(t, dir, "", vars, "upload", "-cw", "-y"); err != nil || len(f.puts) != 2 || strings.Contains(out, "Project codes") {
		t.Errorf("--yes with every code kept: %v\n%s", err, out)
	}

	// and asking again offers them
	out, _, err = executeIn(t, dir, "\n\n\n\n", vars, "upload", "-cw")
	if err != nil || !strings.Contains(out, "Internal, which tops up or trims each day [ADMIN]") || !strings.Contains(out, "[RBX]") || !strings.Contains(out, "Nothing was sent") {
		t.Errorf("asking again: %v\n%s", err, out)
	}
}

func TestUploadOneCodeForASession(t *testing.T) {
	f := &fakeReplicon{token: "secret"}
	dir := uploadDir(t, f.start(t).URL)
	vars := map[string]string{"REPLICON_TOKEN": "secret"}

	// --all on a piece of work's answer takes the whole session
	if _, _, err := executeIn(t, dir, "ADMIN\nGAME-1 --all\nRBX --all\ny\n", vars, "upload", "-cw"); err != nil {
		t.Fatal(err)
	}
	codes, _ := os.ReadFile(filepath.Join(dir, "replicon", "codes.json"))
	if !strings.Contains(string(codes), `"Minecraft": "GAME-1"`) || !strings.Contains(string(codes), `"Roblox": "RBX"`) {
		t.Errorf("both sessions should have one code:\n%s", codes)
	}

	// --code needs no question at all, in any case
	out, _, err := executeIn(t, dir, "", vars, "upload", "-cw", "-y", "--code", "minecraft=GAME-2", "--code", "INTERNAL=ADMIN-2")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := rows(t, f.puts[1]); got["GAME-2"] == "" || got["ADMIN-2"] == "" {
		t.Errorf("got %v", got)
	}
	if _, _, err := execute(t, nil, "upload", "--code", "Minecraft"); !IsUsage(err) {
		t.Errorf("--code without a code: %v", err)
	}
}

func TestUploadKeepsWhatRepliconRefuses(t *testing.T) {
	f := &fakeReplicon{token: "secret", refuse: true}
	dir := uploadDir(t, f.start(t).URL)
	vars := map[string]string{"REPLICON_TOKEN": "secret"}

	_, stderr, err := executeIn(t, dir, "", vars, "upload", "-cw", "-y", "--code", "Minecraft=GAME-999", "--code", "Roblox=RBX", "--code", "Internal=ADMIN")
	if err == nil || !strings.Contains(stderr, "Project GAME-999 not found") || !strings.Contains(err.Error(), "--retry") {
		t.Fatalf("a refusal: %v\n%s", err, stderr)
	}
	kept, _ := filepath.Glob(filepath.Join(dir, "temp", "replicon-2026-11-09-*.json"))
	if len(kept) != 1 {
		t.Fatalf("the refused request should be kept in temp/: %v", kept)
	}
	request, _ := os.ReadFile(kept[0])

	f.refuse = false
	out, _, err := executeIn(t, dir, "", vars, "upload", "--retry")
	if err != nil || len(f.puts) != 1 || f.puts[0] != string(request) || !strings.Contains(out, "Sent") {
		t.Errorf("--retry: %v\n%s", err, out)
	}
	if kept, _ := filepath.Glob(filepath.Join(dir, "temp", "*")); len(kept) != 0 {
		t.Errorf("a request accepted on retry should be removed: %v", kept)
	}
	if out, _, err := executeIn(t, dir, "", vars, "upload", "--retry"); err != nil || !strings.Contains(out, "Nothing in") {
		t.Errorf("--retry with nothing kept: %v\n%s", err, out)
	}
}

func TestUploadAsksForAccountAndToken(t *testing.T) {
	f := &fakeReplicon{token: "secret"}
	srv := f.start(t)
	dir := uploadDir(t, "")
	// the stand-in for discovery is the same server, which only knows one company
	os.MkdirAll(filepath.Join(dir, "replicon"), 0o755)
	os.WriteFile(filepath.Join(dir, "replicon", "account.json"), []byte(`{"services":"`+srv.URL+`/services/"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "replicon", "token"), []byte("stale\n"), 0o600)

	flags := []string{"upload", "-cw", "-y", "--code", "Minecraft=GAME", "--code", "Roblox=RBX", "--code", "Internal=ADMIN"}
	out, _, err := executeIn(t, dir, "pat\nsecret\n", nil, flags...)
	if err != nil || !strings.Contains(out, "Replicon turned the access token away") || len(f.puts) != 1 {
		t.Fatalf("%v\n%s", err, out)
	}
	if token, _ := os.ReadFile(filepath.Join(dir, "replicon", "token")); string(token) != "secret\n" {
		t.Errorf("the fresh token should be kept, got %q", token)
	}
	if account, _ := os.ReadFile(filepath.Join(dir, "replicon", "account.json")); !strings.Contains(string(account), `"login": "pat"`) {
		t.Errorf("the login should be kept:\n%s", account)
	}

	// a token from REPLICON_TOKEN that's turned away isn't asked about
	_, _, err = executeIn(t, dir, "", map[string]string{"REPLICON_TOKEN": "wrong"}, flags...)
	if err == nil || !strings.Contains(err.Error(), "Not authenticated") {
		t.Errorf("got %v", err)
	}
}

func TestUploadDryRunSendsNothing(t *testing.T) {
	dir := uploadDir(t, "")
	out, _, err := executeIn(t, dir, "", nil, "upload", "-cw", "-n", "--code", "Minecraft=GAME", "--code", "Roblox=RBX", "--code", "Internal=ADMIN")
	if err != nil || !strings.Contains(out, "dry run") || !strings.Contains(out, "0:41") || !strings.Contains(out, "as 8:00 a day") {
		t.Errorf("%v\n%s", err, out)
	}
	out, _, err = executeIn(t, dir, "", nil, "upload", "-cw", "-n", "--hours", "7:30", "--code", "Minecraft=GAME", "--code", "Roblox=RBX", "--code", "Internal=ADMIN")
	if err != nil || !strings.Contains(out, "0:11") {
		t.Errorf("--hours 7:30: %v\n%s", err, out)
	}
	out, _, err = executeIn(t, dir, "", nil, "upload", "-pw")
	if err != nil || !strings.Contains(out, "nothing to upload") {
		t.Errorf("an empty week: %v\n%s", err, out)
	}
	for _, hours := range []string{"0", "eight", "7:75", "25"} {
		if _, _, err := execute(t, nil, "upload", "--hours", hours); !IsUsage(err) {
			t.Errorf("--hours %s: %v", hours, err)
		}
	}
	if _, _, err := execute(t, nil, "upload", "--retry", "-n"); !IsUsage(err) {
		t.Errorf("--retry with --dry-run: %v", err)
	}
	if _, _, err := execute(t, nil, "upload", "-cw", "-y"); err == nil || !strings.Contains(err.Error(), "no answer") {
		t.Errorf("--yes with codes missing and nobody to ask: %v", err)
	}
}

func TestUploadPartOfInternal(t *testing.T) {
	f := &fakeReplicon{token: "secret"}
	dir := uploadDir(t, f.start(t).URL)
	vars := map[string]string{"REPLICON_TOKEN": "secret"}

	// Minecraft's one piece of work answered internal makes the session part of Internal
	out, _, err := executeIn(t, dir, "ADMIN\ninternal\nRBX\ny\n", vars, "upload", "-cw")
	if err != nil || !strings.Contains(out, "All of Minecraft's work is part of Internal") {
		t.Fatalf("%v\n%s", err, out)
	}
	got := rows(t, f.puts[0])
	if got["ADMIN"] != "10 2:10 Minecraft · chore/get-started; Internal · standup" || len(got) != 2 {
		t.Errorf("Minecraft should give way under ADMIN: %v", got)
	}

	// and it is offered as such next time, where - gives it codes of its own again
	out, _, err = executeIn(t, dir, "\n-\nGAME-1\n\nn\n", vars, "upload", "-cw")
	if err != nil || !strings.Contains(out, "or - to give each its own [internal]") {
		t.Fatalf("%v\n%s", err, out)
	}
	codes, _ := os.ReadFile(filepath.Join(dir, "replicon", "codes.json"))
	if strings.Contains(string(codes), "part_of_internal") {
		t.Errorf("Minecraft should no longer be part of Internal:\n%s", codes)
	}

	if _, _, err := executeIn(t, dir, "", vars, "upload", "-cw", "-y", "--internal", "roblox"); err != nil {
		t.Fatal(err)
	}
	if got := rows(t, f.puts[1]); got["RBX"] != "" || !strings.Contains(got["ADMIN"], "Roblox · release-1.0") {
		t.Errorf("--internal should take Roblox into Internal: %v", got)
	}
}
