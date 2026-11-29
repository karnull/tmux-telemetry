package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// editor is a stand-in for $EDITOR, which runs a shell script on the draft, $1
func editor(t *testing.T, script string) map[string]string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "editor")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return map[string]string{"EDITOR": path}
}

func reflection(t *testing.T, dir, name string) string {
	t.Helper()
	text, err := os.ReadFile(filepath.Join(dir, "projects", name+".md"))
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// prepend is an editor that writes a line at the top of the draft
const prepend = `{ echo '- shipped 1.0'; cat "$1"; } > "$1.new" && mv "$1.new" "$1"`

func TestReflectSavesOnlyWhatIsAboveTheScissors(t *testing.T) {
	dir := recordsDir(t)
	seen := filepath.Join(t.TempDir(), "seen")
	vars := editor(t, `cp "$1" `+seen+`; `+prepend)

	out, _, err := executeIn(t, dir, "", vars, "project", "reflect", "roblox")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Saved the reflection on Roblox") {
		t.Errorf("got %q", out)
	}
	draft, _ := os.ReadFile(seen)
	for _, want := range []string{"# Roblox", "## What I did", "10/11/2026 to 10/11/2026, on 1 of 1 day(s), 3:50 counted", "release-1.0"} {
		if !strings.Contains(string(draft), want) {
			t.Errorf("the draft is missing %q:\n%s", want, draft)
		}
	}
	saved := reflection(t, dir, "Roblox")
	if !strings.HasPrefix(saved, "- shipped 1.0\n# Roblox\n") || strings.Contains(saved, "3:50") || strings.Contains(saved, ">8") {
		t.Errorf("saved:\n%s", saved)
	}

	out, _, err = executeIn(t, dir, "", editor(t, "true"), "project", "reflect", "Roblox")
	if err != nil || !strings.Contains(out, "unchanged") {
		t.Errorf("an untouched draft: %q, %v", out, err)
	}
	executeIn(t, dir, "", vars, "project", "reflect", "Roblox")
	if again := reflection(t, dir, "Roblox"); again != "- shipped 1.0\n"+saved {
		t.Errorf("a second edit saved:\n%s", again)
	}

	list, _, _ := executeIn(t, dir, "", nil, "project", "list")
	if !strings.Contains(list, "Reflected") || strings.Count(list, "/2026") != 5 {
		t.Errorf("the list should show Roblox's reflection was written:\n%s", list)
	}
}

func TestReflectLeavesTheReflectionAsItWas(t *testing.T) {
	dir := recordsDir(t)
	executeIn(t, dir, "", editor(t, prepend), "project", "reflect", "Roblox")
	before := reflection(t, dir, "Roblox")

	out, _, err := executeIn(t, dir, "", editor(t, `: > "$1"`), "project", "reflect", "Roblox")
	if err != nil || !strings.Contains(out, "left empty") || reflection(t, dir, "Roblox") != before {
		t.Errorf("an emptied draft: %q, %v", out, err)
	}

	_, _, err = executeIn(t, dir, "", editor(t, `echo '- lost' >> "$1"; exit 3`), "project", "reflect", "Roblox")
	if err == nil || !strings.Contains(err.Error(), "status 3") || reflection(t, dir, "Roblox") != before {
		t.Fatalf("a failed editor: %v", err)
	}
	draft := err.Error()[strings.LastIndex(err.Error(), " ")+1:]
	if kept, _ := os.ReadFile(draft); !strings.Contains(string(kept), "- lost") {
		t.Errorf("the draft wasn't kept in %s", draft)
	}
	os.Remove(draft)

	out, _, err = executeIn(t, dir, "", editor(t, "true"), "project", "reflect", "Minecraft")
	if err != nil || !strings.Contains(out, "Nothing was written") || reflection(t, dir, "Minecraft") != "" {
		t.Errorf("an untouched first draft: %q, %v", out, err)
	}
}

func TestReflectAsksWhichProject(t *testing.T) {
	dir := recordsDir(t)
	out, _, err := executeIn(t, dir, "7\nfortnite\n2\n", editor(t, prepend), "project", "reflect")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "1. Minecraft\n2. Roblox\n") || strings.Count(out, "Pick a number from 1 to 2") != 2 {
		t.Errorf("got\n%s", out)
	}
	if reflection(t, dir, "Roblox") == "" || reflection(t, dir, "Minecraft") != "" {
		t.Error("2 should have picked Roblox")
	}

	if _, _, err := executeIn(t, dir, "minecraft\n", editor(t, prepend), "project", "reflect"); err != nil || reflection(t, dir, "Minecraft") == "" {
		t.Errorf("a name typed in any case should pick it: %v", err)
	}

	for _, typed := range []string{"\n", ""} {
		out, _, err := executeIn(t, dir, typed, editor(t, "exit 1"), "project", "reflect")
		if err != nil || strings.Contains(out, "Saved") {
			t.Errorf("%q typed: %q, %v", typed, out, err)
		}
	}
}

func TestReflectNeedsAProject(t *testing.T) {
	if _, _, err := execute(t, nil, "project", "reflect", "Fortnite"); !IsUsage(err) {
		t.Errorf("an unknown project: got %v", err)
	}
	if _, _, err := execute(t, nil, "project", "reflect", "Roblox", "Minecraft"); !IsUsage(err) {
		t.Errorf("two projects: got %v", err)
	}
	if _, _, err := executeIn(t, t.TempDir(), "", nil, "project", "reflect"); err == nil || IsUsage(err) {
		t.Errorf("no records: got %v", err)
	}
}

func TestProjectsCompleteByName(t *testing.T) {
	out, _, err := execute(t, nil, "__complete", "project", "reflect", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "Minecraft\nRoblox\n") {
		t.Errorf("got %q", out)
	}
}
