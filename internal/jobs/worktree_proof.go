// A recorded path is never enough (j_125 plan, section 6). crowsnest removes a job's worktree, and
// deletes its branch, only with six proofs; reopening a closed Space supplies none of them.
//
//  1. a creation mark (layout.Mark), which a restore drops;
//  2. herdr's provenance: a Space open on a linked worktree of the job's repository, at the
//     marked path;
//  3. git agrees: the marked branch is checked out there, and it is job/<this job's id>-…;
//  4. the checkout is inside herdr's worktrees folder, once links are resolved;
//  5. no other job record, of any state, names that path or branch;
//  6. the job's record agrees with the mark.
//
// Writing on a Space crowsnest reopened (a fix job, a Terminal, Land) needs the mark and proofs
// 2, 3 and 5. The branch deleted is always the mark's, after proof 3, never the record's.

package jobs

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jclement/crowsnest/internal/herdr"
	"github.com/jclement/crowsnest/internal/landing"
	"github.com/jclement/crowsnest/internal/layout"
	"github.com/jclement/crowsnest/internal/store"
)

// proofLevel is what the proofs are for.
type proofLevel int

const (
	proofWrite  proofLevel = iota // a fix job, a Terminal or Land on a reopened Space: 1, 2, 3, 5
	proofRemove                   // removing the worktree and deleting its branch: all six
)

// worktreeProof is what the proofs established: the mark, and the Space open on it.
type worktreeProof struct {
	mark      layout.Mark
	workspace string
}

// noMark is why a job without a creation mark is never touched.
const noMark = "nothing proves this worktree is the job's own: it was made before crowsnest marked the worktrees it creates, or the database was restored"

// reopenedKey records that crowsnest reopened job's Space (it is not the one it was made in): writes
// there need the proofs. Under layout's prefix, so a restore drops it with the marks.
func reopenedKey(id int64) string { return layout.KVPrefix + "reopened." + strconv.FormatInt(id, 10) }

// proveWorktree checks the proofs level needs against an open Space on the marked checkout and
// returns what they established, or why one failed ("" when all held).
func (s *Service) proveWorktree(ctx context.Context, job Job, level proofLevel) (worktreeProof, string) {
	id := mustParse(job.ID)
	mark, ok, err := layout.ReadMark(ctx, s.opts.Store, id)
	switch {
	case err != nil:
		return worktreeProof{}, "the job's worktree mark could not be read (" + oneLine(err.Error(), 160) + ")"
	case !ok:
		return worktreeProof{}, noMark
	}
	proof := worktreeProof{mark: mark}
	if level == proofRemove && (!sameDir(job.WorkDir, mark.Path) || job.WorktreeBranch != mark.Branch) { // 6
		return proof, "the job's record (" + job.WorkDir + ", branch " + job.WorktreeBranch + ") is not what crowsnest recorded when it made the worktree (" +
			mark.Path + ", branch " + mark.Branch + ")"
	}
	ws, why := s.markedSpace(ctx, job, mark) // 2
	if why != "" {
		return proof, why
	}
	proof.workspace = ws
	branch, err := landing.CurrentBranch(ctx, mark.Path) // 3
	switch {
	case err != nil:
		return proof, "git cannot read the branch checked out in " + mark.Path + " (" + oneLine(err.Error(), 160) + ")"
	case branch != mark.Branch:
		return proof, "git says " + mark.Path + " has " + firstNonEmptyDir(branch, "a detached HEAD") + " checked out, not the marked branch " + mark.Branch
	case !strings.HasPrefix(mark.Branch, "job/"+strconv.FormatInt(id, 10)+"-"):
		return proof, "the marked branch " + mark.Branch + " is not job/" + strconv.FormatInt(id, 10) + "-…"
	}
	if level == proofRemove { // 4
		if why := s.insideWorktrees(mark.Path); why != "" {
			return proof, why
		}
	}
	if why := s.claimedByAnother(ctx, id, mark); why != "" { // 5
		return proof, why
	}
	return proof, ""
}

// markedSpace is the open Space on the marked checkout: a linked worktree of the job's repository
// at mark.Path (proof 2).
func (s *Service) markedSpace(ctx context.Context, job Job, mark layout.Mark) (string, string) {
	list, err := s.opts.Herdr.WorkspaceList(ctx)
	if err != nil {
		return "", "herdr's Spaces could not be read (" + oneLine(err.Error(), 160) + ")"
	}
	repoKey, err := landing.CommonDir(ctx, job.Dir)
	if err != nil {
		return "", "git cannot read the repository of " + job.Dir + " (" + oneLine(err.Error(), 160) + ")"
	}
	for _, ws := range list {
		if ws.Worktree == nil || !sameDir(ws.Worktree.CheckoutPath, mark.Path) {
			continue
		}
		if !ws.Worktree.IsLinked {
			return "", "herdr says " + mark.Path + " is not a linked git worktree"
		}
		if !sameDir(ws.Worktree.RepoKey, repoKey) {
			return "", "herdr says " + mark.Path + " belongs to the repository " + ws.Worktree.RepoKey + ", not the job's " + repoKey
		}
		return ws.ID, ""
	}
	return "", "no herdr Space is open on the marked worktree " + mark.Path
}

// insideWorktrees says why path is not inside the folder herdr makes worktrees in (proof 4).
func (s *Service) insideWorktrees(path string) string {
	root := s.opts.Launch.WorktreeRoot
	if root == "" {
		root = herdr.WorktreesDir()
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "herdr's worktrees folder " + root + " cannot be resolved"
	}
	realPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "the worktree " + path + " cannot be resolved"
	}
	rel, err := filepath.Rel(realRoot, realPath)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "the worktree " + path + " is not inside herdr's worktrees folder " + root
	}
	return ""
}

// claimedByAnother says which other job names the marked path or branch (proof 5). The job's own
// reviewers and fix jobs work in its worktree and do not count.
func (s *Service) claimedByAnother(ctx context.Context, id int64, mark layout.Mark) string {
	dirs := []string{mark.Path}
	if real, err := filepath.EvalSymlinks(mark.Path); err == nil && real != mark.Path {
		dirs = append(dirs, real)
	}
	records, err := s.opts.Store.ListJobsNamingWorktree(ctx, dirs, mark.Branch)
	if err != nil {
		return "the other jobs' records could not be read (" + oneLine(err.Error(), 160) + ")"
	}
	for _, r := range records {
		if r.ID != id && r.ReviewOf != id && r.FixOf != id {
			return "job " + FormatID(r.ID) + " also names " + mark.Path + " or branch " + mark.Branch
		}
	}
	return ""
}

// spaceFor is the job's Space for removal: the one its record names when that is open (it must
// then be the marked one), else the marked worktree reopened by the mark's branch. A job with no
// mark is never reopened.
func (s *Service) spaceFor(ctx context.Context, job Job) (string, string) {
	recorded := s.workspaceOf(ctx, job)
	if recorded != "" && s.spaceOpen(ctx, recorded) {
		// The record's workspace must be open on the job's own worktree (R10 new-H1).
		if why := s.worktreeIsTheJobs(ctx, recorded, job); why != "" {
			return "", why
		}
		return recorded, ""
	}
	if _, ok, _ := layout.ReadMark(ctx, s.opts.Store, mustParse(job.ID)); !ok {
		return "", "the job's herdr Space is closed and " + noMark
	}
	return s.reopen(ctx, job)
}

func (s *Service) spaceOpen(ctx context.Context, id string) bool {
	list, err := s.opts.Herdr.WorkspaceList(ctx)
	if err != nil {
		return true // unknown: treated as open, so the checks that follow decide
	}
	for _, ws := range list {
		if ws.ID == id {
			return true
		}
	}
	return false
}

// ErrNoMark is Reopen's refusal for a job that has no creation mark.
var ErrNoMark = errors.New(noMark)

// Reopen opens the job's Space again on its worktree, by the mark's branch, and says what the
// proofs allow there. A job with no mark is never reopened.
func (s *Service) Reopen(ctx context.Context, id string) (Job, error) {
	detail, err := s.Get(ctx, id)
	if err != nil {
		return Job{}, err
	}
	job := detail.Job
	switch {
	case s.opts.Herdr == nil:
		return Job{}, invalid("herdr is not connected")
	case job.WorktreeBranch == "" || job.ReviewOf != "" || job.FixOf != "":
		return Job{}, invalid("job %s has no worktree of its own to reopen", id)
	case job.TornDownAt != nil:
		return Job{}, invalid("job %s's worktree is already gone", id)
	}
	if _, ok, _ := layout.ReadMark(ctx, s.opts.Store, mustParse(id)); !ok {
		return Job{}, invalid("%s; remove %s by hand", noMark, job.WorkDir)
	}
	if recorded := s.workspaceOf(ctx, job); recorded != "" && s.spaceOpen(ctx, recorded) {
		return Job{}, invalid("job %s's Space is already open", id)
	}
	if _, why := s.reopen(ctx, job); why != "" {
		return Job{}, invalid("the Space was not reopened: %s", why)
	}
	return s.jobNow(ctx, id, job), nil
}

// reopen opens the marked worktree's Space and records it on the job. herdr's checkout must be the
// marked one; anything else it opened is closed again.
func (s *Service) reopen(ctx context.Context, job Job) (string, string) {
	id := mustParse(job.ID)
	mark, ok, _ := layout.ReadMark(ctx, s.opts.Store, id)
	if !ok {
		return "", noMark
	}
	opened, err := s.opts.Layout.ReopenJobSpace(ctx, job.ProjectID, id, job.Title, job.Dir, mark.Branch)
	if err != nil {
		return "", "herdr could not reopen the worktree of branch " + mark.Branch + " (" + oneLine(err.Error(), 200) + ")"
	}
	tree := opened.Workspace.Worktree
	if tree == nil || !tree.IsLinked || !sameDir(tree.CheckoutPath, mark.Path) {
		if !opened.AlreadyOpen {
			_ = s.opts.Herdr.WorkspaceClose(ctx, opened.Workspace.ID)
		}
		got := "no linked worktree"
		if tree != nil {
			got = tree.CheckoutPath
		}
		return "", "herdr reopened " + got + " for branch " + mark.Branch + ", not the marked worktree " + mark.Path
	}
	_ = s.opts.Store.SetKV(ctx, reopenedKey(id), opened.Workspace.ID)
	_, _ = s.mutate(ctx, job.ID, func(r *store.JobRecord, c *change) error {
		r.WorkspaceID = opened.Workspace.ID
		c.event(EventLand, "Reopened its Space on "+mark.Path+" (branch "+mark.Branch+")", nil)
		return nil
	})
	return opened.Workspace.ID, ""
}

// WriteBlocked says why nothing may write in job's worktree now ("" when it may): a Space crowsnest
// reopened needs the mark and proofs 2, 3 and 5; a job whose Space is closed must be reopened
// first, and one with no mark cannot be. Changes stays readable either way.
func (s *Service) WriteBlocked(ctx context.Context, job Job) string {
	if job.WorktreeBranch == "" || job.WorkDir == "" || s.opts.Herdr == nil || job.ReviewOf != "" || job.FixOf != "" {
		return ""
	}
	id := mustParse(job.ID)
	if _, err := s.opts.Store.GetKV(ctx, reopenedKey(id)); err == nil {
		if _, why := s.proveWorktree(ctx, job, proofWrite); why != "" {
			return why
		}
		return ""
	}
	if recorded := s.workspaceOf(ctx, job); recorded == "" || !s.spaceOpen(ctx, recorded) {
		if _, ok, _ := layout.ReadMark(ctx, s.opts.Store, id); !ok {
			return "the job's Space is closed and " + noMark + ": its Changes are read only"
		}
		return "the job's Space is closed: reopen it first"
	}
	return ""
}

// landProofBlocked is why the proofs stop action on job ("" when they do not): a job with no
// creation mark is never landed or discarded by crowsnest; on a Space it reopened, merging or
// pushing needs the write proofs. A closed Space is reopened by teardown itself.
func (s *Service) landProofBlocked(ctx context.Context, job Job, action string) string {
	if job.WorktreeBranch == "" || job.WorkDir == "" || s.opts.Herdr == nil || job.ReviewOf != "" || job.TornDownAt != nil || job.LandState != "" {
		return ""
	}
	id := mustParse(job.ID)
	if _, ok, _ := layout.ReadMark(ctx, s.opts.Store, id); !ok {
		return "made before marks: " + noMark + ". Remove " + job.WorkDir + " (branch " + job.WorktreeBranch + ") by hand"
	}
	if action == LandDiscard {
		return ""
	}
	if _, err := s.opts.Store.GetKV(ctx, reopenedKey(id)); err == nil {
		if _, why := s.proveWorktree(ctx, job, proofWrite); why != "" {
			return "its Space was reopened and " + why
		}
	}
	return ""
}
