package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// exportDir holds the test records with Internal on the Tuesday and Roblox on
// the Saturday after
func exportDir(t *testing.T) string {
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
	return dir
}

func TestExportAsksForCodesAndWritesCSV(t *testing.T) {
	dir := exportDir(t)

	// Internal, Minecraft's one piece of work, then Roblox as a whole
	out, questions, err := executeIn(t, dir, "ADMIN\nGAME-1\nRBX --all\n", nil, "export")
	if err != nil {
		t.Fatalf("%v\n%s", err, questions)
	}
	// Saturday's 2:00 lands on Tuesday under the same note, and Internal's 0:30 tops up the rest
	want := "date,day,code,time,note\n" +
		"10/11/2026,Tue,RBX,5:50,Roblox · release-1.0; Roblox · weekend\n" +
		"10/11/2026,Tue,GAME-1,1:29,Minecraft · chore/get-started\n" +
		"10/11/2026,Tue,ADMIN,0:41,Internal · standup\n"
	if out != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
	for _, q := range []string{"Saturday 14/11 has 2:00 recorded; its project work moves to the weekdays", "Internal  0:30",
		"Minecraft  1:29, 1 piece(s) of work", "chore/get-started  1:29:", "Roblox  5:50, 2 piece(s) of work"} {
		if !strings.Contains(questions, q) {
			t.Errorf("the questions are missing %q:\n%s", q, questions)
		}
	}
	if strings.Contains(out, "moved") || strings.Contains(out, "from Sat") {
		t.Errorf("a note shouldn't say time was moved:\n%s", out)
	}

	// the codes are kept, so --yes asks nothing, and asking again offers them
	if again, questions, err := executeIn(t, dir, "", nil, "export", "-y"); err != nil || again != want || questions != "Saturday 14/11 has 2:00 recorded; its project work moves to the weekdays.\n" {
		t.Errorf("--yes: %v\n%s%s", err, again, questions)
	}
	_, questions, err = executeIn(t, dir, "\n\n\n", nil, "export")
	if err != nil || !strings.Contains(questions, "Code [ADMIN]") || !strings.Contains(questions, "[GAME-1]") || !strings.Contains(questions, "or - to give each its own [RBX]") {
		t.Errorf("asking again: %v\n%s", err, questions)
	}
	if codes, _ := os.ReadFile(filepath.Join(dir, "codes.json")); !strings.Contains(string(codes), `"Roblox": "RBX"`) {
		t.Errorf("codes.json:\n%s", codes)
	}
}

func TestExportDefaultsToTheCurrentWeek(t *testing.T) {
	dir := exportDir(t)
	flags := []string{"-y", "--code", "Minecraft=GAME", "--code", "Roblox=RBX", "--code", "Internal=ADMIN"}
	if out, _, err := executeIn(t, dir, "", nil, append([]string{"export"}, flags...)...); err != nil || !strings.Contains(out, "10/11/2026") {
		t.Errorf("no period should be this week: %v\n%s", err, out)
	}
	if _, questions, err := executeIn(t, dir, "", nil, append([]string{"export", "-pw"}, flags...)...); err != nil || !strings.Contains(questions, "nothing to export") {
		t.Errorf("-pw should be the week before: %v\n%s", err, questions)
	}
	if out, _, err := executeIn(t, dir, "", nil, append([]string{"export", "--hours", "7:30"}, flags...)...); err != nil || !strings.Contains(out, "ADMIN,0:11") {
		t.Errorf("--hours 7:30: %v\n%s", err, out)
	}
}

func TestExportPartOfInternal(t *testing.T) {
	dir := exportDir(t)
	out, questions, err := executeIn(t, dir, "ADMIN\ninternal\nRBX\n", nil, "export")
	if err != nil || !strings.Contains(questions, "All of Minecraft's work is part of Internal") {
		t.Fatalf("%v\n%s", err, questions)
	}
	if !strings.Contains(out, "ADMIN,2:10,Minecraft · chore/get-started; Internal · standup") || strings.Contains(out, "GAME") {
		t.Errorf("Minecraft should give way under ADMIN:\n%s", out)
	}
	_, questions, err = executeIn(t, dir, "\n-\nGAME-1\n\n", nil, "export")
	if err != nil || !strings.Contains(questions, "or - to give each its own [internal]") {
		t.Fatalf("%v\n%s", err, questions)
	}
	if codes, _ := os.ReadFile(filepath.Join(dir, "codes.json")); strings.Contains(string(codes), "part_of_internal") {
		t.Errorf("Minecraft should no longer be part of Internal:\n%s", codes)
	}
	if out, _, err := executeIn(t, dir, "", nil, "export", "-y", "--internal", "roblox"); err != nil || strings.Contains(out, "RBX") || !strings.Contains(out, "Roblox · release-1.0") {
		t.Errorf("--internal: %v\n%s", err, out)
	}
}

func TestExportOpensTheCSVAndDeletesIt(t *testing.T) {
	dir := exportDir(t)
	seen := filepath.Join(t.TempDir(), "seen")
	vars := editor(t, `cp "$1" `+seen+`; echo "$1" > `+seen+`.path`)
	out, _, err := executeIn(t, dir, "", vars, "export", "-e", "-y", "--code", "Minecraft=GAME", "--code", "Roblox=RBX", "--code", "Internal=ADMIN")
	if err != nil || out != "" {
		t.Fatalf("%v\n%s", err, out)
	}
	if csv, _ := os.ReadFile(seen); !strings.Contains(string(csv), "10/11/2026,Tue,RBX,5:50") {
		t.Errorf("the editor was given:\n%s", csv)
	}
	path, _ := os.ReadFile(seen + ".path")
	if _, err := os.Stat(strings.TrimSpace(string(path))); !os.IsNotExist(err) {
		t.Errorf("%s should be deleted once the editor closes", path)
	}
}

func TestExportUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{"export", "--code", "Minecraft"},
		{"export", "--hours", "0"},
		{"export", "--hours", "7:75"},
		{"export", "--edit", "--print"},
		{"export", "1", "2"},
	} {
		if _, _, err := execute(t, nil, args...); !IsUsage(err) {
			t.Errorf("%v: %v", args, err)
		}
	}
	if _, _, err := executeIn(t, exportDir(t), "", nil, "export", "-y"); err == nil || !strings.Contains(err.Error(), "no answer") {
		t.Errorf("--yes with codes missing and nobody to ask: %v", err)
	}
}
