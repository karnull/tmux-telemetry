package upload

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Codes is the Replicon project code for each piece of work, and Internal's. A
// session can have one code for all its work, which stands in for any of its own,
// or be part of Internal, taking its code and giving way as it does.
type Codes struct {
	Internal string
	work     map[Key]string
	sessions map[string]string
	internal map[string]bool
	latest   map[string]string
}

// Flexible says whether a session's time gives way to the rest of the day's:
// Internal's, and that of any session marked as part of it.
func (c Codes) Flexible(session string) bool { return IsInternal(session) || c.internal[session] }

// PartOfInternal marks a session as part of Internal, or no longer.
func (c *Codes) PartOfInternal(session string, part bool) {
	if c.internal == nil {
		c.internal = map[string]bool{}
	}
	if part {
		c.internal[session] = true
		delete(c.sessions, session)
		return
	}
	delete(c.internal, session)
}

// Code is the code saved for a piece of work, or nothing.
func (c Codes) Code(k Key) string {
	if c.Flexible(k.Session) {
		return c.Internal
	}
	if code := c.sessions[k.Session]; code != "" {
		return code
	}
	return c.work[k]
}

// Session is the code for all of a session's work, if it has one.
func (c Codes) Session(session string) string { return c.sessions[session] }

// SetSession gives all of a session's work one code, now and from now on, or
// with no code, goes back to each piece of work's own.
func (c *Codes) SetSession(session, code string) {
	if c.sessions == nil {
		c.sessions = map[string]string{}
	}
	if code == "" {
		delete(c.sessions, session)
		return
	}
	c.sessions[session] = code
	delete(c.internal, session)
}

// Set saves a piece of work's code.
func (c *Codes) Set(k Key, code string) {
	if IsInternal(k.Session) {
		c.Internal = code
		return
	}
	if c.work == nil {
		c.work = map[Key]string{}
	}
	if c.latest == nil {
		c.latest = map[string]string{}
	}
	c.work[k] = code
	c.latest[k.Session] = code
}

// Suggest is the code most likely meant for a piece of work not seen before:
// the one last given to other work in its session.
func (c Codes) Suggest(k Key) string {
	if code := c.Code(k); code != "" {
		return code
	}
	return c.latest[k.Session]
}

type savedCode struct {
	Session string `json:"session"`
	Work    string `json:"work"`
	Code    string `json:"code"`
}

type savedCodes struct {
	Internal string            `json:"internal"`
	Sessions map[string]string `json:"sessions,omitempty"`
	// sessions whose time is part of Internal's
	PartOfInternal []string    `json:"part_of_internal,omitempty"`
	Work           []savedCode `json:"work"`
	// the last code given in each session, to suggest for its next new work
	Latest map[string]string `json:"latest,omitempty"`
}

// CodesFile is where the codes are kept, among the records.
func CodesFile(records string) string { return filepath.Join(records, "replicon", "codes.json") }

// LoadCodes reads the codes saved, or none if nothing has been saved yet.
func LoadCodes(path string) (Codes, error) {
	codes := Codes{work: map[Key]string{}, sessions: map[string]string{}, internal: map[string]bool{}, latest: map[string]string{}}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return codes, nil
	}
	if err != nil {
		return codes, err
	}
	var saved savedCodes
	if err := json.Unmarshal(data, &saved); err != nil {
		return codes, err
	}
	codes.Internal = saved.Internal
	for _, s := range saved.Work {
		codes.work[Key{s.Session, s.Work}] = s.Code
	}
	for _, session := range saved.PartOfInternal {
		codes.internal[session] = true
	}
	for session, code := range saved.Sessions {
		codes.sessions[session] = code
	}
	for session, code := range saved.Latest {
		codes.latest[session] = code
	}
	return codes, nil
}

// Save writes the codes, whole or not at all, sorted so the file reads well.
func (c Codes) Save(path string) error {
	saved := savedCodes{Internal: c.Internal, Sessions: c.sessions, Work: []savedCode{}, Latest: c.latest}
	for k, code := range c.work {
		saved.Work = append(saved.Work, savedCode{k.Session, k.Work, code})
	}
	sort.Slice(saved.Work, func(i, j int) bool {
		a, b := saved.Work[i], saved.Work[j]
		if !strings.EqualFold(a.Session, b.Session) {
			return strings.ToLower(a.Session) < strings.ToLower(b.Session)
		}
		return a.Work < b.Work
	})
	for session := range c.internal {
		saved.PartOfInternal = append(saved.PartOfInternal, session)
	}
	sort.Strings(saved.PartOfInternal)
	data, err := json.MarshalIndent(saved, "", "  ")
	if err != nil {
		return err
	}
	return writeWhole(path, append(data, '\n'), 0o644)
}

// writeWhole replaces a file through a temporary one beside it, so a crash
// part way through leaves the one before
func writeWhole(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".writing.*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
