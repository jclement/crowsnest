// Network approvals for sandboxed workers (DESIGN.md 25.7).
//
// sbx denies by default what its policy does not allow, and turns each such block into a pending
// approval; the caller gets its 403 at once and is never held (pg_24). crowsnest watches the
// approvals of its own VMs while a sandboxed job is live and answers them itself, on the human's
// word (an agent cannot answer one: Claude's auto mode refused it as undermining oversight):
//
//   - a protected host is dismissed, with no card (it is also denied outright at creation, so this
//     is only the second layer);
//   - a host on the project's pre-approved list is allowed;
//   - anything else is a card: Allow in this project's sandbox, Always allow for this project
//     (adds it to the list; never offered for an IP, a wildcard or a private name), or Dismiss.
//     The answer is applied by crowsnest, scoped to the project's VM, and the job's agent is told
//     to retry.
//
// The agent can also ask before it is blocked, with the allow_host tool: the same rules, and the
// agent's reason shown only in a box labelled as its words.
//
// The cards are crowsnest's own gates (questions.ContextGate), so an agent cannot make one, and
// they are answered from the Inbox card only.

package jobs

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jclement/crowsnest/internal/questions"
	"github.com/jclement/crowsnest/internal/sandbox"
	"github.com/jclement/crowsnest/internal/store"
	"github.com/jclement/crowsnest/internal/termtext"
)

// Context keys of a network card. ContextGate (reserved) marks it; the others travel with it.
const (
	sandboxHostGate     = "sandbox_host"
	ctxSandboxApproval  = "sandbox_approval"
	ctxSandboxNetHost   = "sandbox_net_host"
	ctxSandboxProject   = "sandbox_project"
	ctxSandboxJob       = "sandbox_job"
	hostAnswerAllow     = "allow"
	hostAnswerAlways    = "always"
	hostAnswerDismiss   = "dismiss"
	sandboxNetworkEvery = 5 * time.Second
)

// sandboxAsked remembers the approvals a card was raised for, so one block asks once.
type sandboxAsked struct {
	mu  sync.Mutex
	ids map[string]bool
}

func (a *sandboxAsked) first(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ids == nil {
		a.ids = map[string]bool{}
	}
	if a.ids[id] {
		return false
	}
	a.ids[id] = true
	return true
}

// RunSandboxNetwork watches the approvals of this instance's VMs until ctx ends. It asks sbx only
// while some sandboxed job is live.
func (s *Service) RunSandboxNetwork(ctx context.Context) {
	if s.opts.Sandbox == nil {
		return
	}
	ticker := time.NewTicker(sandboxNetworkEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.pollSandboxApprovals(ctx)
		}
	}
}

// pollSandboxApprovals answers or raises a card for each pending approval of this instance's VMs.
func (s *Service) pollSandboxApprovals(ctx context.Context) {
	cfg := s.opts.Sandbox
	live, err := s.liveSandboxJobs(ctx)
	if err != nil || len(live) == 0 {
		return
	}
	callCtx, cancel := context.WithTimeout(ctx, sandboxCallTimeout)
	out, err := cfg.Run(callCtx, sandbox.ApprovalsArgs()...)
	cancel()
	if err != nil {
		return
	}
	approvals, err := sandbox.ParseApprovals(out.Stdout)
	if err != nil {
		s.opts.Logger.Warn("reading sbx's pending approvals", "err", err)
		return
	}
	for _, approval := range approvals {
		project, ok := cfg.Names.Owns(approval.Sandbox)
		if !ok || len(live[project]) == 0 {
			continue // not ours, or no live job of the project to tell
		}
		host, port := approval.HostPort()
		job := newestActive(live[project])
		switch {
		case approval.BootNoise():
			s.respondApproval(ctx, approval.ID, hostAnswerDismiss)
		case s.protectedHost(host):
			if s.sandboxAsked.first(approval.ID) {
				s.respondApproval(ctx, approval.ID, hostAnswerDismiss)
				_ = s.Journal(ctx, FormatID(job.ID), EventMessage, "The sandbox tried to reach "+host+", a protected host: refused, with no card", nil)
			}
		case slices.Contains(s.sandboxSettingsFor(ctx, project).hosts, strings.ToLower(host)):
			s.respondApproval(ctx, approval.ID, hostAnswerAllow)
		default:
			if s.sandboxAsked.first(approval.ID) {
				if err := s.askHostCard(ctx, job, host, port, approval.ID, ""); err != nil {
					s.opts.Logger.Warn("raising a sandbox network card", "host", host, "err", err)
				}
			}
		}
	}
}

// newestActive is the live job of a project its VM's block most likely came from: the one active
// most recently.
func newestActive(records []store.JobRecord) store.JobRecord {
	best := records[0]
	for _, r := range records[1:] {
		if r.LastActivityAt.After(best.LastActivityAt) {
			best = r
		}
	}
	return best
}

func (s *Service) respondApproval(ctx context.Context, id, option string) {
	callCtx, cancel := context.WithTimeout(ctx, sandboxCallTimeout)
	defer cancel()
	if _, err := s.opts.Sandbox.Run(callCtx, sandbox.RespondArgs(id, option)...); err != nil {
		s.opts.Logger.Warn("answering an sbx approval", "approval", id, "option", option, "err", err)
	}
}

// askHostCard raises the card for host (approval "" for an allow_host request). agentSays is the
// agent's own reason, shown quoted.
func (s *Service) askHostCard(ctx context.Context, job store.JobRecord, host, port, approval, agentSays string) error {
	if s.opts.AskHuman == nil {
		return fmt.Errorf("crowsnest cannot ask the human from here")
	}
	host = termtext.Cap(termtext.Clean(host), 200)
	target := host
	if port != "" {
		target += ":" + termtext.Cap(termtext.Clean(port), 8)
	}
	vm := s.opts.Sandbox.Names.Project(job.ProjectID)
	var body strings.Builder
	title := fmt.Sprintf("Job %s's sandbox wants to reach %s: allow?", FormatID(job.ID), target)
	caller := questions.Caller{PaneID: job.PaneID, JobID: FormatID(job.ID)}
	if approval == "" {
		fmt.Fprintf(&body, "**Host:** %s\n\n**Job:** %s (%s), in the project's sandbox %s\n\n", mdCode(target), FormatID(job.ID), termtext.Cap(termtext.Clean(job.Title), 120), mdCode(vm))
	} else {
		caller = questions.Caller{}
		title = fmt.Sprintf("Project %d · Allow %s in the shared VM?", job.ProjectID, target)
		if s.opts.Projects != nil {
			if project, ok := s.opts.Projects.Project(ctx, job.ProjectID); ok {
				title = fmt.Sprintf("%s · Allow %s in the shared VM?", project.Name, target)
			}
		}
		fmt.Fprintf(&body, "**Host** %s · **VM** %s\n\nsbx cannot identify which job made this request. ", mdCode(target), mdCode(vm))
		body.WriteString("sbx blocked this request: the host is not on its policy or the project's list. The agent already got a 403; once you allow it, crowsnest tells it to retry.\n\n")
	}
	body.WriteString("Allow lets every sandboxed job of this project reach the host until the project's sandbox is removed. A sandbox protects the host; it does not keep the project's jobs apart.\n\n")
	if agentSays != "" {
		body.WriteString("**The agent says** (its words, not crowsnest's):\n\n")
		body.WriteString(fencedQuote(agentSays, 1500))
	}
	options := []questions.Option{{Key: hostAnswerAllow, Label: "Allow in this project's sandbox"}}
	if SandboxHostPattern(host) {
		options = append(options, questions.Option{Key: hostAnswerAlways, Label: "Always allow for this project (adds it to the project's list)"})
	}
	options = append(options, questions.Option{Key: hostAnswerDismiss, Label: "Dismiss"})
	context := map[string]string{questions.ContextGate: sandboxHostGate, ctxSandboxNetHost: host, ctxSandboxProject: fmt.Sprint(job.ProjectID), ctxSandboxJob: FormatID(job.ID)}
	if approval != "" {
		context[ctxSandboxApproval] = approval
	}
	question, err := s.opts.AskHuman(ctx, questions.AskInput{
		Title: termtext.Cap(termtext.Clean(title), 200), BodyMD: body.String(),
		Kind: questions.KindChoice, Options: options, Recommend: hostAnswerDismiss, Context: context,
	}, caller)
	if err != nil {
		return err
	}
	_ = s.Journal(ctx, FormatID(job.ID), EventQuestion, "Asked you whether the sandbox may reach "+target+" ("+question.ID+")", map[string]any{"question": question.ID})
	return nil
}

// IsSandboxHostQuestion reports whether a question is a network card.
func IsSandboxHostQuestion(question questions.Question) bool {
	return question.Context[questions.ContextGate] == sandboxHostGate
}

// SandboxHostSettled applies the human's answer to a network card: allow (and always, which also
// adds the host to the project's list) answers sbx's approval, or adds a VM-scoped rule, and tells
// the job's agent to retry; anything else dismisses it. As for job approvals, an allow with a note
// is not taken as an allow: crowsnest cannot follow a condition.
func (s *Service) SandboxHostSettled(ctx context.Context, question questions.Question) {
	if s.opts.Sandbox == nil || !IsSandboxHostQuestion(question) || question.Status == questions.StatusOpen {
		return
	}
	host := question.Context[ctxSandboxNetHost]
	approval := question.Context[ctxSandboxApproval]
	jobID := question.Context[ctxSandboxJob]
	project, err := ParseProjectContext(question.Context[ctxSandboxProject])
	if err != nil || host == "" || s.protectedHost(host) {
		return
	}
	answer := ""
	if question.Status == questions.StatusAnswered {
		answer, _ = question.AnswerValue.(string)
	}
	if strings.TrimSpace(question.AnswerNote) != "" && answer != hostAnswerDismiss {
		answer = "" // a qualified allow is not consent
	}
	vm := s.opts.Sandbox.Names.Project(project)
	notify := func(message string) {
		if approval == "" {
			s.tellSandboxAgent(ctx, jobID, message)
			return
		}
		live, _ := s.liveSandboxJobs(ctx)
		for _, r := range live[project] {
			s.tellSandboxAgent(ctx, FormatID(r.ID), message)
		}
	}
	if answer != hostAnswerAllow && answer != hostAnswerAlways {
		if approval != "" {
			s.respondApproval(ctx, approval, hostAnswerDismiss)
		}
		notify(fmt.Sprintf("[crowsnest network] %s was not allowed in this sandbox (%s). Work without it, or ask with allow_host saying why.", host, question.ID))
		return
	}
	allowed := false
	if approval != "" {
		callCtx, cancel := context.WithTimeout(ctx, sandboxCallTimeout)
		_, err := s.opts.Sandbox.Run(callCtx, sandbox.RespondArgs(approval, hostAnswerAllow)...)
		cancel()
		allowed = err == nil
	}
	if !allowed && !SandboxHostPattern(host) {
		_ = s.Journal(ctx, jobID, EventMessage, "Could not allow "+host+": sbx no longer offers the approval, and it is not a host name crowsnest gives a rule for", nil)
		return
	}
	if !allowed {
		callCtx, cancel := context.WithTimeout(ctx, sandboxCallTimeout)
		_, err := s.opts.Sandbox.Run(callCtx, sandbox.AllowArgs(vm, host)...)
		cancel()
		if err != nil {
			_ = s.Journal(ctx, jobID, EventMessage, "Could not allow "+host+" in the sandbox: "+oneLine(err.Error(), 200), nil)
			return
		}
	}
	if answer == hostAnswerAlways && SandboxHostPattern(host) {
		if settings, err := s.opts.Store.GetProjectSandbox(ctx, project); err == nil && !slices.Contains(SandboxHostList(settings.Hosts), host) {
			settings.Hosts = strings.TrimSpace(settings.Hosts + "\n" + host)
			_ = s.opts.Store.SetProjectSandbox(ctx, project, settings)
		}
	}
	_ = s.Journal(ctx, jobID, EventMessage, "You allowed "+host+" in the project's sandbox ("+question.ID+")", nil)
	notify(fmt.Sprintf("[crowsnest network] %s is allowed in this sandbox now (%s); retry what failed.", host, question.ID))
}

// cleanAskedHost turns what an agent typed into a host name: a scheme, a path and a port are taken
// off, in that order. SandboxHostPattern decides whether what is left is one.
func cleanAskedHost(text string) string {
	host := strings.ToLower(strings.TrimSpace(text))
	if _, rest, ok := strings.Cut(host, "://"); ok {
		host = rest
	}
	if h, _, ok := strings.Cut(host, "/"); ok {
		host = h
	}
	if h, _, ok := strings.Cut(host, ":"); ok {
		host = h
	}
	return strings.TrimSuffix(host, ".")
}

// ParseProjectContext reads a project id from a question's context.
func ParseProjectContext(text string) (int64, error) {
	var id int64
	_, err := fmt.Sscan(text, &id)
	if err == nil && id <= 0 {
		err = fmt.Errorf("no project")
	}
	return id, err
}

// tellSandboxAgent types a line to job id's agent when it is live.
func (s *Service) tellSandboxAgent(ctx context.Context, id, text string) {
	numeric, err := ParseID(id)
	if err != nil || s.opts.Herdr == nil {
		return
	}
	r, err := s.opts.Store.GetJob(ctx, numeric)
	if err != nil || State(r.State).Terminal() || r.PaneID == "" {
		return
	}
	if err := s.sendText(ctx, r.PaneID, firstNonEmptyDir(r.AgentName, AgentName(id)), text); err != nil {
		_ = s.Journal(ctx, id, EventMessage, "Could not tell the agent: "+oneLine(err.Error(), 160), nil)
	}
}

// AskAllowHost is the allow_host tool: a sandboxed agent asks for host before it is blocked. A
// protected host is refused at once; a pre-approved one is allowed at once; anything else is a
// card. It says, in words for the agent, what happened.
func (s *Service) AskAllowHost(ctx context.Context, caller AgentCaller, host, reason string) (string, error) {
	if s.opts.Sandbox == nil {
		return "", invalid("sandboxes are not available on this server")
	}
	id, err := ParseID(caller.JobID)
	if err != nil {
		return "", invalid("only a sandboxed job's agent can ask for a host")
	}
	r, err := s.opts.Store.GetJob(ctx, id)
	if err != nil {
		return "", err
	}
	if !liveSandbox(r) || State(r.State).Terminal() {
		return "", invalid("your job does not run in a sandbox; there is nothing to allow")
	}
	host = cleanAskedHost(host)
	if !SandboxHostPattern(host) {
		return "", invalid("give one plain host name, such as registry.npmjs.org (no wildcard, IP address, list or option); crowsnest offers only real host names")
	}
	if s.protectedHost(host) {
		return "", invalid("%s is a protected host: it is never allowed from a sandbox, and no card is raised", host)
	}
	vm := s.opts.Sandbox.Names.Project(r.ProjectID)
	if slices.Contains(s.sandboxSettingsFor(ctx, r.ProjectID).hosts, host) {
		callCtx, cancel := context.WithTimeout(ctx, sandboxCallTimeout)
		_, err := s.opts.Sandbox.Run(callCtx, sandbox.AllowArgs(vm, host)...)
		cancel()
		if err == nil {
			return host + " is on the project's list and is allowed now; retry.", nil
		}
	}
	if err := s.askHostCard(ctx, r, host, "", "", reason); err != nil {
		return "", err
	}
	return "Asked the human whether " + host + " may be reached. Keep working on what does not need it; a [crowsnest network] message says when it is allowed.", nil
}
