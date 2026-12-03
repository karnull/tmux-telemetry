package upload

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Account is who uploads to Replicon, and where.
type Account struct {
	Login    string `json:"login"`
	Services string `json:"services,omitempty"`
}

// Folder holds everything upload keeps among the records: the account, the
// codes, the access token, and the requests Replicon has yet to accept.
type Folder struct{ Records string }

func (f Folder) path(name string) string { return filepath.Join(f.Records, "replicon", name) }

// Codes is where the project codes are kept.
func (f Folder) Codes() string { return f.path("codes.json") }

// Account reads who uploads, or nobody yet.
func (f Folder) Account() (Account, error) {
	var a Account
	data, err := os.ReadFile(f.path("account.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return a, nil
	}
	if err != nil {
		return a, err
	}
	return a, json.Unmarshal(data, &a)
}

// SaveAccount keeps who uploads, and where.
func (f Folder) SaveAccount(a Account) error {
	data, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return err
	}
	return writeWhole(f.path("account.json"), append(data, '\n'), 0o644)
}

// Token is the access token kept, or nothing.
func (f Folder) Token() (string, error) {
	data, err := os.ReadFile(f.path("token"))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return strings.TrimSpace(string(data)), err
}

// SaveToken keeps the access token where only its owner can read it.
func (f Folder) SaveToken(token string) error {
	return writeWhole(f.path("token"), []byte(token+"\n"), 0o600)
}

// Pending is where a request is kept until Replicon accepts it.
func (f Folder) Pending() string { return filepath.Join(f.Records, "temp") }

// Keep writes a request for a timesheet starting on a day to the pending folder,
// and gives its path, to be removed once Replicon accepts it.
func (f Folder) Keep(start time.Time, request []byte, now time.Time) (string, error) {
	if err := os.MkdirAll(f.Pending(), 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(f.Pending(), fmt.Sprintf("replicon-%s-%d.json", start.Format(time.DateOnly), now.UnixNano()))
	return path, writeWhole(path, request, 0o600)
}

// Kept lists the requests Replicon has yet to accept, the oldest first.
func (f Folder) Kept() ([]string, error) {
	paths, err := filepath.Glob(filepath.Join(f.Pending(), "replicon-*.json"))
	sort.Strings(paths)
	return paths, err
}
