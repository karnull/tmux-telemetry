package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileNamesRoundTrip(t *testing.T) {
	for _, name := range []string{"orchard", "my project", "../../etc/passwd", ".hidden", "50%", `back\slash`, "tab\there", "snö"} {
		file := fileName(name)
		if strings.ContainsAny(file, `/\`) || strings.HasPrefix(file, ".") {
			t.Errorf("%q is kept as %q, outside a file of its own", name, file)
		}
		if got, ok := nameOf(file); !ok || got != name {
			t.Errorf("%q came back from %q as %q", name, file, got)
		}
	}
	if got := fileName("my project"); got != "my project.md" {
		t.Errorf("a plain name is kept as %q", got)
	}
	if _, ok := nameOf("50%2.md"); ok {
		t.Error("a broken escape was read as a name")
	}
}

func TestStore(t *testing.T) {
	store := StoreBeside(t.TempDir())
	if text, err := store.Read("orchard"); err != nil || text != "" {
		t.Fatalf("a reflection never written read as %q, %v", text, err)
	}
	if err := store.Write("orchard", "# orchard\n"); err != nil {
		t.Fatal(err)
	}
	if err := store.Write("../harbour", "# harbour\n"); err != nil {
		t.Fatal(err)
	}
	if text, _ := store.Read("orchard"); text != "# orchard\n" {
		t.Errorf("read back %q", text)
	}
	if err := os.WriteFile(filepath.Join(store.Dir, ".writing.123"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	written, err := store.Written()
	if err != nil {
		t.Fatal(err)
	}
	if len(written) != 2 || written["orchard"].IsZero() || written["../harbour"].IsZero() {
		t.Errorf("got %v", written)
	}

	all := WithReflections([]Project{{Name: "orchard", Days: 1}}, written)
	if len(all) != 2 || all[1].Name != "../harbour" || all[1].Recorded() {
		t.Errorf("got %+v", all)
	}
}
