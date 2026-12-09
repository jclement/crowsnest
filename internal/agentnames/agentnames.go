// Package agentnames keeps the optional human names given to agents (DESIGN.md 12.13): "Bob" for
// the Crowsnest lead, "Ann" for job 12's builder. A name is shown as its agent's tab and chat
// title, found by ⌘K, said first in its spoken lines ("Bob here, …"), and pointed out to the
// orchestrator when a message to it mentions the name. Names are stored as one JSON map in the
// key-value store, keyed by the agent's crowsnest name: orchestrator, lead-<slug> or job-<n>.
package agentnames

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Key is the kv key of the map.
const Key = "agents.names"

var (
	agentPattern = regexp.MustCompile(`^(orchestrator|lead-[a-z0-9][a-z0-9-]{0,31}|job-[0-9]{1,9})$`)
	namePattern  = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} '.-]{0,23}$`)
)

// ErrInvalid is a refused agent or name; its message says why.
var ErrInvalid = errors.New("invalid agent name")

// KV is the store the names live in; *store.Store implements it.
type KV interface {
	GetKV(ctx context.Context, key string) (string, error)
	SetKV(ctx context.Context, key, value string) error
}

// All returns every agent's name. Unreadable or invalid entries are dropped.
func All(ctx context.Context, kv KV) map[string]string {
	out := map[string]string{}
	if kv == nil {
		return out
	}
	raw, err := kv.GetKV(ctx, Key)
	if err != nil || raw == "" {
		return out
	}
	var stored map[string]string
	if json.Unmarshal([]byte(raw), &stored) != nil {
		return out
	}
	for agent, name := range stored {
		if agentPattern.MatchString(agent) && namePattern.MatchString(name) {
			out[agent] = name
		}
	}
	return out
}

// Of returns one agent's name, "" when it has none.
func Of(ctx context.Context, kv KV, agent string) string {
	if agent == "" {
		return ""
	}
	return All(ctx, kv)[agent]
}

// Set names an agent; an empty name takes its name away. It returns the map in force.
func Set(ctx context.Context, kv KV, agent, name string) (map[string]string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if !agentPattern.MatchString(agent) {
		return nil, fmt.Errorf("%w: %q is not the orchestrator, a lead (lead-<slug>) or a job's agent (job-<n>)", ErrInvalid, agent)
	}
	if name != "" && !namePattern.MatchString(name) {
		return nil, fmt.Errorf("%w: a name is up to 24 letters, digits, spaces, ' . or -", ErrInvalid)
	}
	names := All(ctx, kv)
	delete(names, agent)
	if name != "" {
		names[agent] = name
	}
	raw, err := json.Marshal(names)
	if err != nil {
		return nil, fmt.Errorf("encoding the agents' names: %w", err)
	}
	if err := kv.SetKV(ctx, Key, string(raw)); err != nil {
		return nil, fmt.Errorf("storing the agents' names: %w", err)
	}
	return names, nil
}

// Introduce opens a spoken line with its agent's name ("Bob here, the deploy is done."), unless
// it already starts with the name. No name: the line as it is.
func Introduce(name, sentence string) string {
	if name == "" || sentence == "" || strings.HasPrefix(strings.ToLower(sentence), strings.ToLower(name)) {
		return sentence
	}
	return name + " here, " + lowerFirst(sentence)
}

// lowerFirst lowers the first letter unless the first word looks like a name or an acronym (a
// second capital in it, or "I").
func lowerFirst(sentence string) string {
	word, _, _ := strings.Cut(sentence, " ")
	if word == "I" || strings.HasPrefix(word, "I'") || len(word) < 2 || strings.ToLower(word[1:]) != word[1:] {
		return sentence
	}
	return strings.ToLower(sentence[:1]) + sentence[1:]
}

// Mentions is the note added to a message for the orchestrator that names agents: who each
// mentioned name is, and, when a name is shared, that it should ask which one is meant. Matching
// is a guess (a whole word, any case); "" when no name is mentioned.
func Mentions(text string, names map[string]string) string {
	byName := map[string][]string{}
	shown := map[string]string{}
	for agent, name := range names {
		pattern := regexp.MustCompile(`(?i)(^|[^\p{L}\p{N}])` + regexp.QuoteMeta(name) + `($|[^\p{L}\p{N}])`)
		if pattern.MatchString(text) {
			key := strings.ToLower(name)
			byName[key] = append(byName[key], agent)
			shown[key] = name
		}
	}
	if len(byName) == 0 {
		return ""
	}
	keys := make([]string, 0, len(byName))
	for key := range byName {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		agents := byName[key]
		sort.Strings(agents)
		described := make([]string, len(agents))
		for i, agent := range agents {
			described[i] = describe(agent)
		}
		if len(agents) == 1 {
			parts = append(parts, fmt.Sprintf("%q is %s", shown[key], described[0]))
		} else {
			parts = append(parts, fmt.Sprintf("%q is the name of more than one agent (%s): ask which one is meant", shown[key], strings.Join(described, ", ")))
		}
	}
	return "[crowsnest: names in this message, a guess from the names you gave agents: " + strings.Join(parts, "; ") + ".]"
}

// describe says an agent's crowsnest name the way the orchestrator finds it.
func describe(agent string) string {
	switch {
	case agent == "orchestrator":
		return "you, the orchestrator"
	case strings.HasPrefix(agent, "job-"):
		return fmt.Sprintf("%s (job j_%s)", agent, strings.TrimPrefix(agent, "job-"))
	case strings.HasPrefix(agent, "lead-"):
		return fmt.Sprintf("%s (the lead of project %s)", agent, strings.TrimPrefix(agent, "lead-"))
	}
	return agent
}
