package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// Decision is a question only a human may answer. Answer == "" means open.
type Decision struct {
	ID         string   `json:"id"`
	Question   string   `json:"question"`
	Options    []string `json:"options"`
	Budget     int      `json:"budget"`
	Answer     string   `json:"answer,omitempty"`
	ResolvedAt string   `json:"resolved_at,omitempty"`
}

// Claim records that one worktree chose to keep working on an assumed answer.
// Claims count against the decision's speculation budget.
type Claim struct {
	Decision string `json:"decision"`
	Option   string `json:"option"`
	Worktree string `json:"worktree"`
	Branch   string `json:"branch"`
}

// Ledger is the shared state of one repository. It lives in the git common
// dir, so every worktree of the repository sees the same file.
type Ledger struct {
	Base      string     `json:"base"`
	Decisions []Decision `json:"decisions"`
	Claims    []Claim    `json:"claims"`
}

func (l *Ledger) decision(id string) *Decision {
	for i := range l.Decisions {
		if l.Decisions[i].ID == id {
			return &l.Decisions[i]
		}
	}
	return nil
}

func (l *Ledger) decisionMap() map[string]Decision {
	m := map[string]Decision{}
	for _, d := range l.Decisions {
		m[d.ID] = d
	}
	return m
}

func ledgerDir() (string, error) {
	common, err := git("", "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", errors.New("not inside a git repository")
	}
	return filepath.Join(common, "presume"), nil
}

// withLedger runs fn under an exclusive flock on the ledger. If fn returns
// save=true the ledger is written to a temp file and renamed into place, so a
// reader never sees a half-written file.
func withLedger(fn func(l *Ledger) (save bool, err error)) error {
	d, err := ledgerDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(d, 0o755); err != nil {
		return err
	}
	lf, err := os.OpenFile(filepath.Join(d, "ledger.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer lf.Close()
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)

	path := filepath.Join(d, "ledger.json")
	var l Ledger
	b, err := os.ReadFile(path)
	if err == nil {
		if err := json.Unmarshal(b, &l); err != nil {
			return fmt.Errorf("corrupt ledger %s: %w", path, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	save, err := fn(&l)
	if err != nil || !save {
		return err
	}
	out, _ := json.MarshalIndent(l, "", "  ")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, out, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
