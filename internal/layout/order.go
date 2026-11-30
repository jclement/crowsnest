package layout

import "slices"

// Kind is what a workspace crowsnest made is for.
type Kind string

// The kinds of workspace.
const (
	KindOrchestrator Kind = "orchestrator"
	KindProject      Kind = "project" // a project's own: its lead, and jobs without a worktree
	KindJob          Kind = "job"     // a job's worktree, or an unfiled job's directory
)

// Space is a workspace crowsnest made.
type Space struct {
	ID        string `json:"id"` // herdr's workspace id
	Kind      Kind   `json:"kind"`
	ProjectID int64  `json:"project_id,omitempty"` // 0 for an unfiled job
	JobID     int64  `json:"job_id,omitempty"`     // the job a KindJob workspace is named for
	// Label is the name crowsnest last gave it. A workspace called anything else was renamed by
	// the human and keeps their name.
	Label string `json:"label"`
	// Placed: it has been put where it belongs once. After that its place is the human's.
	Placed bool `json:"placed,omitempty"`
}

// Move puts a workspace directly before another, or last when Before is empty.
type Move struct{ ID, Before string }

// Moves says how to place the spaces that have not been placed yet, given the session's
// workspaces in order. Only those spaces move: placed ones stay where they are (the human may
// have moved them), and so does every workspace that is not in spaces.
//
//   - the orchestrator goes first;
//   - an unfiled job goes after the orchestrator and the unfiled jobs that follow it;
//   - a project's workspace stays where it is, unless jobs of its project were placed before it
//     existed: then it goes directly before the first of them;
//   - a project's job goes after its project's workspace and the jobs that follow it there; with
//     no project workspace, after the last placed job of its project, else it stays.
func Moves(order []string, spaces []Space) []Move {
	order = slices.Clone(order)
	byID := map[string]Space{}
	var todo []Space
	for _, space := range spaces {
		if !slices.Contains(order, space.ID) {
			continue
		}
		byID[space.ID] = space
		if !space.Placed {
			todo = append(todo, space)
		}
	}
	slices.SortStableFunc(todo, func(a, b Space) int {
		if a.Kind != b.Kind {
			return kindRank(a.Kind) - kindRank(b.Kind)
		}
		if a.JobID != b.JobID {
			if a.JobID < b.JobID {
				return -1
			}
			return 1
		}
		return slices.Index(order, a.ID) - slices.Index(order, b.ID)
	})
	var moves []Move
	for _, space := range todo {
		before, move := placeFor(order, byID, space)
		if move {
			if next := moveBefore(order, space.ID, before); !slices.Equal(next, order) {
				order = next
				moves = append(moves, Move{ID: space.ID, Before: before})
			}
		}
		space.Placed = true
		byID[space.ID] = space
	}
	return moves
}

func kindRank(kind Kind) int {
	return slices.Index([]Kind{KindOrchestrator, KindProject, KindJob}, kind)
}

// placeFor is the workspace space goes directly before ("" for last), and whether it moves.
func placeFor(order []string, byID map[string]Space, space Space) (before string, move bool) {
	rest := slices.DeleteFunc(slices.Clone(order), func(id string) bool { return id == space.ID })
	at := func(i int) string {
		if i < len(rest) {
			return rest[i]
		}
		return ""
	}
	// sibling: a placed job of the same project (or, like this one, of none).
	sibling := func(id string) bool {
		other, ours := byID[id]
		return ours && other.Placed && other.Kind == KindJob && other.ProjectID == space.ProjectID
	}
	// The workspace this one's group starts with: the orchestrator's, or the project's.
	head := slices.IndexFunc(rest, func(id string) bool {
		other, ours := byID[id]
		if space.ProjectID == 0 {
			return ours && other.Kind == KindOrchestrator
		}
		return ours && other.Kind == KindProject && other.ProjectID == space.ProjectID
	})
	switch {
	case space.Kind == KindOrchestrator:
		return at(0), true
	case space.Kind == KindProject:
		first := slices.IndexFunc(rest, sibling)
		return at(max(first, 0)), first >= 0
	case head >= 0:
		next := head + 1
		for next < len(rest) && sibling(rest[next]) {
			next++
		}
		return at(next), true
	}
	for i := len(rest) - 1; i >= 0; i-- {
		if sibling(rest[i]) {
			return at(i + 1), true
		}
	}
	if space.ProjectID == 0 {
		return at(0), true // no orchestrator (--no-orchestrator): unfiled work leads the list
	}
	return "", false
}

// moveBefore is order with id moved directly before another id, or last when before is empty.
func moveBefore(order []string, id, before string) []string {
	out := slices.DeleteFunc(slices.Clone(order), func(other string) bool { return other == id })
	if i := slices.Index(out, before); before != "" && i >= 0 {
		return slices.Insert(out, i, id)
	}
	return append(out, id)
}
