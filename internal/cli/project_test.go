package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestProjectList(t *testing.T) {
	for _, args := range [][]string{{"project", "list"}, {"project"}} {
		out, _, err := execute(t, nil, args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		minecraft, roblox := strings.Index(out, "Minecraft"), strings.Index(out, "Roblox")
		// both were last worked on the 10th, so they go by name
		if minecraft < 0 || roblox < minecraft {
			t.Errorf("%v: want Minecraft, then Roblox:\n%s", args, out)
		}
		for _, want := range []string{"10/11/2026", "1:29", "3:50"} {
			if !strings.Contains(out, want) {
				t.Errorf("%v: missing %q:\n%s", args, want, out)
			}
		}
	}

	out, _, err := execute(t, nil, "project", "list", "-f", "json")
	if err != nil {
		t.Fatal(err)
	}
	var list []struct {
		Name, First, Last string
		Days, Minutes     int
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(list) != 2 || list[1].Name != "Roblox" || list[1].First != "2026-11-10" || list[1].Minutes != 230 {
		t.Errorf("got %+v", list)
	}
}

func TestProjectListWithNothingRecorded(t *testing.T) {
	out, _, err := execute(t, nil, "project", "list", "--dir", t.TempDir())
	if err != nil || !strings.Contains(out, "No projects recorded") {
		t.Errorf("got %q, %v", out, err)
	}
	if _, _, err := execute(t, nil, "project", "list", "-f", "csv"); !IsUsage(err) {
		t.Errorf("-f csv: want a usage error, got %v", err)
	}
	if _, _, err := execute(t, nil, "project", "list", "orchard"); !IsUsage(err) {
		t.Errorf("an operand: want a usage error, got %v", err)
	}
}
