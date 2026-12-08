// The one-time backfill of creation marks (j_125 plan, section 6). Jobs made before marks existed
// have none, so nothing would ever remove their worktrees. Once, at upgrade, a job whose Space is
// open now and provably on its own worktree is marked: its record's workspace is open on a linked
// worktree at its work directory (worktreeIsTheJobs, against herdr's live provenance) and git's
// branch there is job/<id>-… and the record's. The record is used only to match; the mark's
// values are what herdr and git report. Any other job stays unmarked: Land and Discard refuse it.

package jobs

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jclement/crowsnest/internal/herdr"
	"github.com/jclement/crowsnest/internal/landing"
	"github.com/jclement/crowsnest/internal/layout"
	"github.com/jclement/crowsnest/internal/store"
)

// marksBackfilledKey records that the backfill ran. Not under layout's prefix: a restore must not
// run it again over the restored records.
const marksBackfilledKey = "jobs.worktree_marks_backfilled"

// backfillMarks runs the backfill once per database, when herdr answers. It reports whether it ran.
func (s *Service) backfillMarks(ctx context.Context) bool {
	if s.opts.Herdr == nil {
		return false
	}
	if _, err := s.opts.Store.GetKV(ctx, marksBackfilledKey); !errors.Is(err, store.ErrNotFound) {
		return err == nil // done before; an unreadable flag is tried again later
	}
	list, err := s.opts.Herdr.WorkspaceList(ctx)
	if err != nil {
		return false // herdr not answering yet: the next tick tries again
	}
	records, err := s.opts.Store.ListOpenWorktrees(ctx)
	if err != nil {
		return false
	}
	marked := []string{}
	for _, record := range records {
		if s.backfillOne(ctx, record, list) {
			marked = append(marked, FormatID(record.ID))
		}
	}
	if err := s.opts.Store.SetKV(ctx, marksBackfilledKey, s.opts.Now().UTC().Format(time.RFC3339)); err != nil {
		return false
	}
	s.opts.Logger.Info("worktree marks backfilled for the jobs whose Space is open", "marked", strings.Join(marked, " "))
	return true
}

func (s *Service) backfillOne(ctx context.Context, record store.JobRecord, list []herdr.Workspace) bool {
	if _, ok, err := layout.ReadMark(ctx, s.opts.Store, record.ID); ok || err != nil {
		return false
	}
	job := s.toJob(record, 0)
	if record.WorkspaceID == "" || s.worktreeIsTheJobs(ctx, record.WorkspaceID, job) != "" {
		return false
	}
	var checkout string
	for _, ws := range list {
		if ws.ID == record.WorkspaceID && ws.Worktree != nil {
			checkout = ws.Worktree.CheckoutPath
		}
	}
	branch, err := landing.CurrentBranch(ctx, checkout)
	if checkout == "" || err != nil || branch != record.WorktreeBranch || !strings.HasPrefix(branch, "job/"+strconv.FormatInt(record.ID, 10)+"-") {
		return false
	}
	if err := layout.WriteMark(ctx, s.opts.Store, record.ID, layout.Mark{Path: checkout, Branch: branch, At: s.opts.Now().UTC(), Backfilled: true}); err != nil {
		return false
	}
	_ = s.Journal(ctx, job.ID, EventLand, "Marked its worktree "+checkout+" (branch "+branch+") as its own: made before crowsnest marked worktrees, and open now", nil)
	return true
}
