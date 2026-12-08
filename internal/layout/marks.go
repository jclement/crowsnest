// The creation mark (j_125 plan, section 6): when crowsnest creates a job's worktree it records
// the checkout's path and branch as herdr reported them, under kv layout.worktree.<job>. It is
// what proves, later, that a worktree is the job's own: a job record alone never does, since a
// restored backup's records name another session's checkouts. A restore drops every layout.* key
// (KVPrefix), so a restored record has no mark and crowsnest removes nothing on its word.

package layout

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jclement/crowsnest/internal/store"
)

// Mark is what crowsnest saw when it made a job's worktree.
type Mark struct {
	Path   string    `json:"path"`
	Branch string    `json:"branch"`
	At     time.Time `json:"at"`
	// Backfilled: written once at upgrade for a worktree made before marks existed, from what
	// herdr and git reported for its open Space then (BackfillMarks).
	Backfilled bool `json:"backfilled,omitempty"`
}

// MarkKey is the kv key of job's mark.
func MarkKey(jobID int64) string { return KVPrefix + "worktree." + strconv.FormatInt(jobID, 10) }

// KV is what reading and writing a mark needs.
type KV interface {
	GetKV(ctx context.Context, key string) (string, error)
	SetKV(ctx context.Context, key, value string) error
}

// ReadMark returns job's mark; ok is false when there is none or it cannot be parsed (treated the
// same: no proof). err is a failure to read the store.
func ReadMark(ctx context.Context, kv interface {
	GetKV(ctx context.Context, key string) (string, error)
}, jobID int64,
) (Mark, bool, error) {
	raw, err := kv.GetKV(ctx, MarkKey(jobID))
	if errors.Is(err, store.ErrNotFound) {
		return Mark{}, false, nil
	}
	if err != nil {
		return Mark{}, false, err
	}
	mark, ok := parseMark(raw)
	return mark, ok, nil
}

// parseMark reads a stored mark; one that does not parse, or lacks a path or a branch, is no
// proof, the same as none.
func parseMark(raw string) (Mark, bool) {
	var mark Mark
	if json.Unmarshal([]byte(raw), &mark) != nil || mark.Path == "" || mark.Branch == "" {
		return Mark{}, false
	}
	return mark, true
}

// WriteMark records job's mark. Only the code that made the worktree (or the one-time backfill)
// calls it; never after a reopen.
func WriteMark(ctx context.Context, kv KV, jobID int64, mark Mark) error {
	if mark.Path == "" || mark.Branch == "" {
		return fmt.Errorf("a worktree mark needs a path and a branch (got %q, %q)", mark.Path, mark.Branch)
	}
	raw, err := json.Marshal(mark)
	if err != nil {
		return err
	}
	return kv.SetKV(ctx, MarkKey(jobID), string(raw))
}
