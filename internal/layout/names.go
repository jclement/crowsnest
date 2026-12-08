// Package layout keeps the herdr session in the shape of crowsnest's model (DESIGN.md 5.2):
//
//	Home               (the orchestrator's, its tab "orchestrator")
//	unfiled work
//	a project          (its lead in a tab "lead")
//	its work           (one workspace per job worktree, named for the work)
//
// names.go and order.go are the rules, pure functions; keeper.go applies them. Everything here
// renames or reorders, or opens something new: nothing in this package closes, restarts or moves
// a pane, and a workspace crowsnest did not create is never touched.
package layout

import (
	"fmt"
	"strings"
	"unicode"
)

// maxTitle is how much of a job's title a workspace's name keeps, in characters. herdr's sidebar
// shows fewer, so the words that matter are the first ones.
const maxTitle = 40

// minCut is the shortest a title is cut to at a word's end; one long word is cut mid-word.
const minCut = maxTitle / 2

// clean makes text safe as a label: control and invisible format characters (which would draw on
// a terminal's sidebar, or reorder it) become spaces, and runs of space become one.
func clean(text string) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == unicode.ReplacementChar {
			return ' '
		}
		return r
	}, text)
	return strings.Join(strings.Fields(text), " ")
}

// shorten cuts text to at most limit characters, at the end of a word where it can, with "…".
func shorten(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	cut := limit - 1 // room for the ellipsis
	for end := cut; end >= minCut; end-- {
		if runes[end] == ' ' {
			cut = end
			break
		}
	}
	return strings.TrimRight(string(runes[:cut]), " ,;:.-") + "…"
}

// ProjectLabel is the name of a project's workspace: the project's name as it was typed.
func ProjectLabel(name, slug string) string {
	if label := clean(name); label != "" {
		return label
	}
	return slug
}

// WorkLabel is the name of a job's workspace: "<project>: <title>", or the title alone for an
// unfiled job and for a title that already starts with the project's name. jobID ("j_3") is the
// name only of a job whose title has nothing to show.
func WorkLabel(project, title, jobID string) string {
	title, project = clean(title), clean(project)
	if title == "" {
		title = "job " + jobID
	}
	if project == "" || startsWithName(title, project) {
		return shorten(title, maxTitle)
	}
	return project + ": " + shorten(title, maxTitle)
}

// startsWithName reports whether title starts with name as whole words, whatever the case: "Tally
// Ho" starts with the project "Tally", "Tallyho" does not.
func startsWithName(title, name string) bool {
	t, n := []rune(strings.ToLower(title)), []rune(strings.ToLower(name))
	if len(t) < len(n) || string(t[:len(n)]) != string(n) {
		return false
	}
	return len(t) == len(n) || (!unicode.IsLetter(t[len(n)]) && !unicode.IsDigit(t[len(n)]))
}

// Work is a job whose workspace needs a name.
type Work struct {
	JobID   int64
	Project string // the project's name; "" for an unfiled job
	Title   string
}

// WorkLabels names each job's workspace. Jobs whose names would be the same all carry their id,
// so none of them reads as "the" one.
func WorkLabels(work []Work) map[int64]string {
	labels, count := map[int64]string{}, map[string]int{}
	for _, w := range work {
		if _, seen := labels[w.JobID]; seen {
			continue
		}
		labels[w.JobID] = WorkLabel(w.Project, w.Title, formatJob(w.JobID))
		count[strings.ToLower(labels[w.JobID])]++
	}
	for id, label := range labels {
		if count[strings.ToLower(label)] > 1 {
			labels[id] = label + " (" + formatJob(id) + ")"
		}
	}
	return labels
}

// HomeLabel is the name of the orchestrator's workspace, Home (DESIGN.md 12.12). It was
// "orchestrator" before; the keeper renames that one.
const HomeLabel = "Home"

// Labels of tabs that are not a job's.
const (
	TabLead         = "lead"
	TabOrchestrator = "orchestrator"
	TabTerminal     = "terminal"
)

// TabLabel is the name of a job's tab: its role and its id ("builder j_3"). The id is how the
// app, the agents and a search in herdr find it.
func TabLabel(role string, jobID int64) string {
	if role = clean(role); role == "" {
		role = "job"
	}
	return role + " " + formatJob(jobID)
}

// oldTabLabel is what a job's tab was called before it was named by role: its agent's name.
func oldTabLabel(jobID int64) string { return fmt.Sprintf("job-%d", jobID) }

func formatJob(id int64) string { return fmt.Sprintf("j_%d", id) }
