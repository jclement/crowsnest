package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

type scope struct{ Kind, Target string }
type rule struct {
	scope
	Decision string
}

const (
	once    = "Allow once"
	session = "Allow for this session"
	always  = "Always allow"
	block   = "Always deny"
	forget  = "Delete rule"
	deny    = "Deny"
)

func (s scope) rememberable() bool {
	return s.Kind == "open" || s.Kind == "ssh-host" || (s.Kind == "op" && (s.Target == "op whoami" || s.Target == "op account list"))
}

func (s scope) options(edit bool) []string {
	labels := []string{deny, once}
	if edit {
		labels = []string{"Cancel"}
	}
	// Only host-bound SSH login data includes a destination key.
	if s.Kind == "copy" || s.Kind == "open" || s.Kind == "op" || s.Kind == "ssh-host" {
		labels = append(labels, session)
	}
	if s.rememberable() {
		labels = append(labels, always)
	}
	labels = append(labels, block)
	if edit {
		labels = append(labels, forget)
	}
	return labels
}
func (s scope) label() string {
	if s.Kind == "open" {
		return "All web links from this Crowsnest"
	}
	return s.Target
}

type ruleBook struct {
	mu      sync.Mutex
	path    string
	entries map[scope]string
	loadErr error
}

func newRules(origin string) *ruleBook {
	dir, err := os.UserConfigDir()
	if err != nil {
		return &ruleBook{loadErr: err, entries: make(map[scope]string)}
	}
	return loadRules(filepath.Join(dir, "crowsnest", "crowlink", fmt.Sprintf("%x.json", sha256.Sum256([]byte(origin)))))
}

func loadRules(path string) *ruleBook {
	b := &ruleBook{path: path, entries: make(map[scope]string)}
	data, err := os.ReadFile(path) //nolint:gosec // per-origin file in the user's config directory
	if errors.Is(err, os.ErrNotExist) {
		return b
	}
	var saved []rule
	if err != nil || json.Unmarshal(data, &saved) != nil {
		b.loadErr = errors.New("cannot load rules")
		return b
	}
	for _, r := range saved {
		if r.Decision == block || (r.rememberable() && r.Decision == always) {
			b.entries[r.scope] = r.Decision
		}
	}
	return b
}
func (b *ruleBook) get(s scope) string {
	if b == nil {
		return ""
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.entries[s]
}
func (b *ruleBook) list() []rule {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.sorted()
}
func (b *ruleBook) sorted() []rule {
	rows := make([]rule, 0, len(b.entries))
	for s, d := range b.entries {
		rows = append(rows, rule{s, d})
	}
	slices.SortFunc(rows, func(a, b rule) int { return strings.Compare(a.Kind+" "+a.Target, b.Kind+" "+b.Target) })
	return rows
}
func (b *ruleBook) set(s scope, decision string) error {
	if !slices.Contains(s.options(true), decision) || decision == "Cancel" {
		return errors.New("unsupported rule")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	before := b.entries[s]
	if decision == forget {
		delete(b.entries, s)
	} else {
		b.entries[s] = decision
	}
	if (before == "" || before == session) && (decision == session || decision == forget) {
		return nil
	}
	if err := b.save(); err != nil {
		if before == "" {
			delete(b.entries, s)
		} else {
			b.entries[s] = before
		}
		return err
	}
	return nil
}
func (b *ruleBook) save() error {
	if b.loadErr != nil {
		return b.loadErr
	}
	rows := slices.DeleteFunc(b.sorted(), func(r rule) bool { return r.Decision == session })
	dir := filepath.Dir(b.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".rules-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	err = json.NewEncoder(f).Encode(rows)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), b.path)
}
