package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Store is the folder that holds a reflection for each project, as Markdown.
type Store struct{ Dir string }

// StoreBeside keeps reflections in a folder of their own among the records.
func StoreBeside(records string) Store { return Store{Dir: filepath.Join(records, "projects")} }

// fileName turns a session name, whatever it holds, into a file of its own in
// the store, still readable as the name where it can be
func fileName(name string) string {
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c == '%' || c == '/' || c == '\\' || c < 0x20 || c == 0x7f || (c == '.' && i == 0) {
			fmt.Fprintf(&b, "%%%02X", c)
			continue
		}
		b.WriteByte(c)
	}
	return b.String() + ".md"
}

// nameOf reads a project's name back from its file's, which fileName escaped.
func nameOf(file string) (string, bool) {
	base, ok := strings.CutSuffix(file, ".md")
	if !ok || base == "" {
		return "", false
	}
	var out []byte
	for i := 0; i < len(base); i++ {
		if base[i] != '%' {
			out = append(out, base[i])
			continue
		}
		if i+3 > len(base) {
			return "", false
		}
		c, err := strconv.ParseUint(base[i+1:i+3], 16, 8)
		if err != nil {
			return "", false
		}
		out = append(out, byte(c))
		i += 2
	}
	return string(out), true
}

// Path is where a project's reflection is kept.
func (s Store) Path(name string) string { return filepath.Join(s.Dir, fileName(name)) }

// Read is a project's reflection, or nothing if it has none yet.
func (s Store) Read(name string) (string, error) {
	text, err := os.ReadFile(s.Path(name))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return string(text), err
}

// Write keeps a project's reflection, whole or not at all: a crash part way
// through leaves the one before it.
func (s Store) Write(name, text string) error {
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.Dir, ".writing.*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(text); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.Path(name))
}

// Written is when each project with a reflection last had it changed.
func (s Store) Written() (map[string]time.Time, error) {
	entries, err := os.ReadDir(s.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]time.Time{}, nil
	}
	if err != nil {
		return nil, err
	}
	written := map[string]time.Time{}
	for _, e := range entries {
		name, ok := nameOf(e.Name())
		if e.IsDir() || !ok || strings.HasPrefix(e.Name(), ".writing.") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		written[name] = info.ModTime()
	}
	return written, nil
}

// WithReflections adds the projects only a reflection knows, such as one from
// records since moved elsewhere, after every one recorded.
func WithReflections(projects []Project, written map[string]time.Time) []Project {
	known := map[string]bool{}
	for _, p := range projects {
		known[p.Name] = true
	}
	var extra []Project
	for name := range written {
		if !known[name] {
			extra = append(extra, Project{Name: name})
		}
	}
	sort.Slice(extra, func(i, j int) bool { return strings.ToLower(extra[i].Name) < strings.ToLower(extra[j].Name) })
	return append(projects, extra...)
}
