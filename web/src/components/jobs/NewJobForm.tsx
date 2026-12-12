// NewJobForm: the one text box (DESIGN.md 6.2 and 12), and the one form a job is given with: Now's
// job box, and the Jobs view's New job sheet. "What needs doing?" is the brief; where,
// role, done-when and engine sit behind one disclosure. With no directory the job goes to the
// orchestrator. Cmd/Ctrl+Enter gives the job from the keyboard. Files (DESIGN.md 8.6) are pasted,
// dropped on the form or picked with the paperclip; the agent finds them listed in its brief.
//
// With a project chosen in the Jobs view's switcher (DESIGN.md 21.1) the job is that project's:
// "To the lead" (no directory; the project's lead holds it, as the orchestrator holds unfiled
// ones) or "As a job" (a job agent, the directory and defaults prefilled from the project; the
// server fills anything left unset from the project's defaults too).
//
// R11: the "+" sheet chooses the project up front ("For", starting on the last one a job went
// to); a send says so as the decision screen's answers do ("Giving…", "Still sending…", "Not
// sent" with Retry and the text kept), each submit carries one Idempotency-Key for all its
// retries (lib/giveJob.ts), and a given job ends on a line in the form that stays until you type
// again, with the job one tap away.
import { EngineNote } from "./EngineNote";
import { useNavigate } from "@tanstack/react-router";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { AlertTriangle, Check, ChevronDown, ChevronRight, FolderSearch, RefreshCw, Send } from "lucide-react";
import { useCallback, useEffect, useId, useRef, useState, type FormEvent, type KeyboardEvent } from "react";
import { api, endpoints, queryKeys } from "../../lib/api";
import { forgetSubmitKey, lastProject, rememberProject, submitKey } from "../../lib/giveJob";
import { onJobDraft, takeJobDraft } from "../../lib/jobDraft";
import { emptyDraft, useKeptDraft } from "../../lib/keptDraft";
import { LATE_REQUEST_MS } from "../../lib/pending";
import { findProject, useMe, useDirs, useProjectSandbox, useProjects, useRoles } from "../../lib/queries";
import type { CreateJobRequest, Job } from "../../lib/jobs";
import { leadRunning, type ProjectView } from "../../lib/projects";
import { AttachButtons, AttachmentTray, DropOverlay } from "../attach/AttachmentTray";
import { DirPicker } from "../browse/DirPicker";
import { uploadHold, useAttachments, useFileDrop, usePasteToAttach } from "../attach/useAttachments";
import { Button } from "../ui/Button";
import { useToast } from "../ui/toast-context";

interface NewJobFormProps {
  /** Called with the job once it is created (the view selects it). */
  onCreated?: (job: Job) => void;
  /** The project the board shows: the job is given to it. */
  project?: ProjectView;
  /** Focus the brief on mount (the Jobs view's New job sheet). */
  autoFocus?: boolean;
  /** Offer "For" (a project or the orchestrator) above the brief: the phone's "+" sheet. */
  chooseProject?: boolean;
  /** Called with the slug a job was given to ("" for the orchestrator), for a "For" kept outside. */
  onGiven?: (slug: string) => void;
  /** Keep this form's text to itself (Give it again's copy of an old brief), not in the kept draft. */
  ownDraft?: boolean;
}

/** What the last submit is doing: sending (late once it waits), failed, or given. */
type SendState =
  | { kind: "idle" }
  | { kind: "sending"; late: boolean }
  | { kind: "failed"; message: string }
  | { kind: "given"; job: Job; where: string };

type Destination = "lead" | "job";

const inputClass =
  "min-h-11 w-full rounded border border-border-strong bg-surface px-2 text-sm text-heading placeholder:text-muted focus-visible:outline-2 focus-visible:outline-accent md:min-h-8";

export function NewJobForm({ onCreated, project: given, autoFocus, chooseProject, onGiven, ownDraft }: NewJobFormProps) {
  const toast = useToast();
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => void (mounted.current = false);
  }, []);
  const projects = useProjects();
  const [chosenSlug, setChosenSlug] = useState(() => (chooseProject ? lastProject() : ""));
  const live = (projects.data?.projects ?? []).filter((candidate) => !candidate.archived);
  const chosen = chooseProject ? findProject(live, chosenSlug) : undefined;
  const project = given ?? chosen;
  const kept = useKeptDraft();
  const own = useState(emptyDraft);
  const [draft, updateDraft] = ownDraft ? own : kept;
  const { brief, doneWhen } = draft;
  const [sendState, setSendState] = useState<SendState>({ kind: "idle" });
  // Typing again clears a failure or the given line: it was about the text before.
  const setBrief = useCallback(
    (value: string | ((current: string) => string)) => {
      updateDraft((current) => ({ ...current, brief: typeof value === "function" ? value(current.brief) : value }));
      setSendState((state) => (state.kind === "failed" || state.kind === "given" ? { kind: "idle" } : state));
    },
    [updateDraft],
  );
  const setDoneWhen = (value: string) => updateDraft((current) => ({ ...current, doneWhen: value }));
  // A kept "Done when" is never sent unseen: the options open with it.
  const [open, setOpen] = useState(!!doneWhen);
  const [dir, setDir] = useState(project?.dir ?? "");
  const [role, setRole] = useState(project?.default_role ?? "");
  const [engine, setEngine] = useState(project?.default_engine || "claude");
  // "" is the project's sandbox setting; "off" runs this one job on the host (DESIGN.md 25.2).
  const [sandbox, setSandbox] = useState<"" | "off">("");
  const [destination, setDestination] = useState<Destination>("lead");
  // A different project prefills its own directory and defaults (the brief typed so far stays).
  const projectId = project?.id;
  const [prefilledFor, setPrefilledFor] = useState(projectId);
  if (prefilledFor !== projectId) {
    setPrefilledFor(projectId);
    setDir(project?.dir ?? "");
    setRole(project?.default_role ?? "");
    setEngine(project?.default_engine || "claude");
    setSandbox("");
    setDestination("lead");
  }
  const queryClient = useQueryClient();
  const create = useMutation({
    mutationFn: ({ request, key }: { request: CreateJobRequest; key: string }) => endpoints.createJob(request, key),
    onSettled: () => Promise.all([queryClient.invalidateQueries({ queryKey: queryKeys.jobs }), queryClient.invalidateQueries({ queryKey: queryKeys.dirs })]),
  });
  const sending = sendState.kind === "sending";
  useEffect(() => {
    if (!sending) return;
    const timer = setTimeout(() => setSendState((state) => (state.kind === "sending" ? { kind: "sending", late: true } : state)), LATE_REQUEST_MS);
    return () => clearTimeout(timer);
  }, [sending]);
  const ids = useId();
  const briefRef = useRef<HTMLTextAreaElement>(null);
  const formRef = useRef<HTMLFormElement>(null);
  const attachments = useAttachments();
  const insertText = useCallback((text: string) => {
    const box = briefRef.current;
    const start = box?.selectionStart ?? Number.MAX_SAFE_INTEGER;
    const end = box?.selectionEnd ?? start;
    setBrief((current) => current.slice(0, start) + text + current.slice(end));
  }, [setBrief]);
  const onPaste = usePasteToAttach(attachments, insertText);
  const dropping = useFileDrop(formRef, attachments.add, attachments.enabled);
  const worker = project && destination === "job" ? project.id : 0;
  const host = useMe().data?.features?.name || "host";
  const projectVM = useProjectSandbox(worker);
  const params = new URLSearchParams({ dir: dir.trim(), engine, role }).toString();
  const placement = useQuery({
    queryKey: ["placement", worker, params, projectVM.data?.enabled],
    queryFn: () => api<{ sandbox: boolean }>("/projects/" + worker + "/placement?" + params),
    enabled: !!worker && !!projectVM.data?.enabled,
    retry: false,
  });
  const checking = !!worker && (projectVM.isPending || (projectVM.data?.enabled && placement.isPending));
  const failed = !!worker && (projectVM.isError || (projectVM.data?.enabled && placement.isError));
  const inVM = !!worker && !!projectVM.data?.enabled && !!placement.data?.sandbox && sandbox !== "off";
  const blocked = inVM && (!projectVM.data?.available || (projectVM.data?.status && projectVM.data.status.state !== "ready"));
  const hold = uploadHold(attachments) || (failed ? "Check the job location before submitting." : checking ? "Checking where this job will run…" : inVM && attachments.ids.length ? "The VM cannot read these files. Remove them and paste the relevant text." : blocked ? projectVM.data?.status?.detail || "Restore sbx or choose Off for this job." : "");
  const location = failed ? "Location unavailable" : checking ? "Checking location…" : !worker && project ? "Lead on " + host : inVM ? (blocked ? "VM unavailable" : "Project VM · Linux · Checks in VM · Reviewers on " + host)
    : sandbox === "off" && worker ? host + " · Outside VM for this job" : !project && !dir.trim() ? "Orchestrator on " + host
    : host + (engine === "codex" ? " · Codex sandbox" : "") + (projectVM.data?.enabled ? " · Outside project VM" : "");

  /** The last draft the palette put in the box. */
  const offeredRef = useRef<string | null>(null);
  // A draft from the command palette ("Open the full form"): fill the box, open the options, focus.
  useEffect(() => {
    const take = () => {
      const draft = takeJobDraft();
      if (!draft) return;
      // It replaces an earlier draft left as it came, and goes after anything the person wrote:
      // that text is kept.
      const untouched = offeredRef.current;
      offeredRef.current = draft.brief;
      setBrief((current) => (!current.trim() || current === untouched || current === draft.brief ? draft.brief : `${current}\n\n${draft.brief}`));      setOpen(true);
      requestAnimationFrame(() => {
        const box = briefRef.current;
        if (!box) return;
        box.focus();
        box.setSelectionRange(box.value.length, box.value.length);
      });
    };
    take();
    return onJobDraft(take);
  }, [setBrief]);

  const submit = (event?: FormEvent) => {
    event?.preventDefault();
    if (!brief.trim() || hold || sending) return;
    if (typeof navigator !== "undefined" && navigator.onLine === false) {
      setSendState({ kind: "failed", message: "This browser is offline. Your text is kept; give it again when the connection is back." });
      return;
    }
    const files = attachments.ids.length > 0 ? { attachments: attachments.ids } : {};
    const request = !project
      ? { brief, dir: dir.trim() || undefined, role: role || undefined, done_when: doneWhen.trim() || undefined, engine, ...files }
      : destination === "lead"
        ? { brief, project_id: project.id, to: "lead" as const, done_when: doneWhen.trim() || undefined, ...files }
        : {
            brief, project_id: project.id, to: "job" as const, dir: dir.trim() || undefined, role: role || undefined, done_when: doneWhen.trim() || undefined, engine,
            ...(sandbox ? { sandbox } : worker ? { expected_sandbox: inVM } : {}), ...files,
          };
    const fingerprint = JSON.stringify(request);
    const slug = project?.slug ?? "";
    setSendState({ kind: "sending", late: false });
    // mutateAsync: the sheet may be closed while this waits. The kept text must still be emptied
    // once it is given (or it would be given again), and the result said somewhere.
    void create.mutateAsync({ request, key: submitKey(fingerprint) }).then(
      (job) => {
        forgetSubmitKey(fingerprint);
        rememberProject(slug);
        // Only the text that was sent: the form may have been opened again and written in since.
        updateDraft((current) => (current.brief === brief && current.doneWhen === doneWhen ? emptyDraft : current));
        const where = job.sandbox ? "to the project VM" : project && destination === "lead" ? `to ${project.name}'s lead` : job.dir ? `to an agent in ${job.dir.split("/").filter(Boolean).pop()}` : "to the orchestrator";
        if (!mounted.current) return void toast.show({ tone: "success", title: `${job.id} given ${where}` });
        onGiven?.(slug);
        attachments.clear();
        setSandbox("");
        setSendState({ kind: "given", job, where });
        onCreated?.(job);
      },
      // The key is kept: Retry sends the same submit, which the server makes once.
      (error: Error) => {
        if (!mounted.current) return void toast.show({ tone: "danger", title: "The job was not given", description: error.message });
        setSendState({ kind: "failed", message: error.message });
      },
    );
  };

  const onKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.key === "Enter" && (event.metaKey || event.ctrlKey)) submit();
  };

  const submitGroup = (
    <span className="ml-auto flex items-center gap-2">
      {hold && <span className="text-2xs font-medium text-warning">{hold}</span>}
      <AttachButtons attachments={attachments} />
      <Button type="submit" variant="primary" icon={Send} disabled={!brief.trim() || !!hold || sending}>
        {sending ? "Giving…" : "Give job"}
      </Button>
    </span>
  );

  return (
    <form ref={formRef} onSubmit={submit} aria-label="New job" className="relative flex flex-col gap-2 border-b border-border p-3">
      <DropOverlay active={dropping} label="Drop files to give with the job" />
      {chooseProject && !given && (
        <label className="flex items-center gap-2 text-xs font-medium text-muted">
          For
          <select
            value={chosen ? chosenSlug : ""}
            onChange={(event) => setChosenSlug(event.target.value)}
            className="h-11 min-w-0 flex-1 rounded border border-border-strong bg-surface px-2 text-sm text-heading md:h-8"
          >
            <option value="">The orchestrator (no project)</option>
            {live.map((candidate) => (
              <option key={candidate.slug} value={candidate.slug}>
                {candidate.name}
              </option>
            ))}
          </select>
        </label>
      )}
      <label htmlFor={`${ids}-brief`} className="sr-only">
        What needs doing?
      </label>
      <textarea
        ref={briefRef}
        id={`${ids}-brief`}
        value={brief}
        onChange={(event) => setBrief(event.target.value)}
        onKeyDown={onKeyDown}
        onPaste={onPaste}
        rows={brief.includes("\n") ? 4 : 2}
        placeholder="What needs doing?"
        autoFocus={autoFocus}
        className={`${inputClass} resize-y py-2`}
      />
      <AttachmentTray attachments={attachments} />
      {project && <DestinationToggle project={project} value={destination} onChange={(value) => { setDestination(value); setSandbox(""); }} />}
      <div className="rounded border border-border bg-surface px-2 py-1.5 text-xs text-muted">
        <span className="font-medium text-heading">{location}</span>
        {sandbox && worker > 0 && <Button compact onClick={() => setSandbox("")}>Undo</Button>}
        {inVM && !hold && <p>Paste text here. Attached files stay on the host.</p>}
        {failed && <p role="alert">{projectVM.isError ? "Could not verify sandbox settings." : placement.error?.message || "Could not verify job location."} <Button compact onClick={() => void (projectVM.isError ? projectVM.refetch() : placement.refetch())}>Retry</Button></p>}
      </div>
      {/* R10 (Fable polish): the toggle says it holds options, and open they sit between it and
          Give job, never below the button that sends them. */}
      <div className="flex flex-wrap items-center gap-2">
        <button
          type="button"
          aria-expanded={open}
          aria-controls={`${ids}-options`}
          onClick={() => setOpen(!open)}
          className="inline-flex min-h-11 items-center gap-1 rounded px-1 text-xs text-muted hover:text-heading md:min-h-7"
        >
          {open ? <ChevronDown className="h-3.5 w-3.5" aria-hidden /> : <ChevronRight className="h-3.5 w-3.5" aria-hidden />}
          <span className="font-medium">Options</span> ·{" "}
          {project && destination === "lead" ? `To ${project.name}'s lead${doneWhen.trim() ? " · done when…" : ""}` : optionsSummary(dir, role, engine)}
        </button>
        {!open && submitGroup}
      </div>
      {open && (
        <>
          {project && destination === "lead" ? (
            <LeadOptions ids={ids} doneWhen={doneWhen} setDoneWhen={setDoneWhen} />
          ) : (
            <Options ids={ids} dir={dir} setDir={(value) => { setDir(value); setSandbox(""); }} role={role} setRole={(value) => { setRole(value); setSandbox(""); }} doneWhen={doneWhen} setDoneWhen={setDoneWhen} engine={engine} setEngine={(value) => { setEngine(value); setSandbox(""); }} project={project} sandboxed={!!placement.data?.sandbox} sandbox={sandbox} setSandbox={setSandbox} />
          )}
          <div className="flex">{submitGroup}</div>
        </>
      )}
      <GiveStatus state={sendState} onRetry={() => submit()} />
    </form>
  );
}

/** The line under the form: sending, still sending, not sent with Retry, or the job given. */
function GiveStatus({ state, onRetry }: { state: SendState; onRetry: () => void }) {
  const navigate = useNavigate();
  if (state.kind === "failed") {
    return (
      <div role="alert" className="flex items-start gap-2 text-xs font-medium text-danger">
        <AlertTriangle className="mt-px h-3.5 w-3.5 shrink-0" aria-hidden />
        <span className="min-w-0 flex-1">Not given: {state.message}</span>
        <button
          type="button"
          onClick={onRetry}
          className="-my-1 inline-flex min-h-11 shrink-0 items-center gap-1 rounded border border-danger/60 px-2 text-xs text-danger hover:bg-danger/10 md:min-h-6"
        >
          <RefreshCw className="h-3.5 w-3.5" aria-hidden />
          Retry
        </button>
      </div>
    );
  }
  if (state.kind === "given") {
    return (
      <p role="status" className="flex flex-wrap items-center gap-x-1.5 text-xs text-success">
        <Check className="h-3.5 w-3.5 shrink-0" aria-hidden />
        <span className="min-w-0">
          Given {state.where}: <span className="text-heading">{state.job.title}</span>
        </span>
        <button
          type="button"
          onClick={() => void navigate({ to: "/jobs", search: { job: state.job.id } })}
          className="inline-flex min-h-11 items-center font-medium text-accent hover:underline md:min-h-0"
        >
          Open {state.job.id}
        </button>
      </p>
    );
  }
  return (
    <p role="status" aria-live="polite" className={state.kind === "sending" && state.late ? "text-xs font-medium text-warning" : "sr-only"}>
      {state.kind === "sending" ? (state.late ? "Still sending: the server has not answered yet. It is given once when it does; your text is kept." : "Giving…") : ""}
    </p>
  );
}

/** "To the lead" or "As a job", for a project's job; with a word on whether the lead will start. */
function DestinationToggle({ project, value, onChange }: { project: ProjectView; value: Destination; onChange: (value: Destination) => void }) {
  const leadOff = !leadRunning(project.lead);
  return (
    <div className="flex flex-wrap items-center gap-2">
      <div role="radiogroup" aria-label={`Give it to ${project.name}`} className="inline-flex rounded-md border border-border bg-surface-sunken p-0.5">
        {(["lead", "job"] as const).map((option) => (
          <button
            key={option}
            type="button"
            role="radio"
            aria-checked={value === option}
            onClick={() => onChange(option)}
            className={`inline-flex min-h-11 items-center rounded px-3 text-xs font-medium md:min-h-7 ${value === option ? "bg-surface text-heading shadow-sm ring-1 ring-border" : "text-muted hover:text-heading"}`}
          >
            {option === "lead" ? "To the lead" : "As a job"}
          </button>
        ))}
      </div>
      <span className="text-2xs text-muted">
        {value === "lead"
          ? leadOff
            ? project.lead_start === "manual"
              ? "The lead is off; it holds the job once you start it."
              : "The lead is off; it starts for this job."
            : `${project.name}'s lead plans it and hands work out.`
          : `A job agent in ${project.dir}.`}
      </span>
    </div>
  );
}

/** A lead's job takes only a done-when: the lead decides where and how. */
function LeadOptions({ ids, doneWhen, setDoneWhen }: { ids: string; doneWhen: string; setDoneWhen: (value: string) => void }) {
  return (
    <div id={`${ids}-options`} className="grid gap-2">
      <label className="flex flex-col gap-1 text-2xs font-medium text-muted">
        Done when
        <input value={doneWhen} onChange={(event) => setDoneWhen(event.target.value)} placeholder="tests pass and the README says how" className={inputClass} />
      </label>
    </div>
  );
}

/** One line saying where the job will go, shown on the disclosure. */
function optionsSummary(dir: string, role: string, engine: string): string {
  const where = dir.trim() ? dir.trim().split("/").filter(Boolean).pop() : "the orchestrator";
  const parts = [`To ${where}`];
  if (role) parts.push(role);
  if (engine !== "claude") parts.push(engine);
  return parts.join(" · ");
}

interface OptionsProps {
  ids: string;
  dir: string;
  setDir: (value: string) => void;
  role: string;
  setRole: (value: string) => void;
  doneWhen: string;
  setDoneWhen: (value: string) => void;
  engine: string;
  setEngine: (value: string) => void;
  project?: ProjectView;
  sandboxed: boolean;
  sandbox: "" | "off";
  setSandbox: (value: "" | "off") => void;
}

function Options({ ids, dir, setDir, role, setRole, doneWhen, setDoneWhen, engine, setEngine, project, sandboxed, sandbox, setSandbox }: OptionsProps) {
  const dirs = useDirs();
  const roles = useRoles();
  const [browsing, setBrowsing] = useState(false);
  const labelClass = "flex flex-col gap-1 text-2xs font-medium text-muted";
  return (
    <div id={`${ids}-options`} className="grid gap-2 sm:grid-cols-2">
      <div className="flex flex-col gap-1">
        <label htmlFor={`${ids}-where`} className={labelClass}>
          {project ? `Where (empty for ${project.name}'s directory)` : "Where (a directory or repo; empty for the orchestrator)"}
        </label>
        <div className="flex gap-1">
          <input id={`${ids}-where`} value={dir} onChange={(event) => setDir(event.target.value)} list={`${ids}-dirs`} placeholder="~/src/project" className={`${inputClass} font-mono`} />
          <Button icon={FolderSearch} onClick={() => setBrowsing(true)} title="Browse for a folder" aria-label="Browse for a folder" className="shrink-0">
            <span className="hidden sm:inline">Browse…</span>
          </Button>
        </div>
        <datalist id={`${ids}-dirs`}>
          {(dirs.data ?? []).map((entry) => (
            <option key={entry.path} value={entry.path}>
              {entry.label}
            </option>
          ))}
        </datalist>
        <DirPicker open={browsing} onClose={() => setBrowsing(false)} initialPath={dir || project?.dir} title="Where should the job run?" purpose="job" onSelect={(path) => setDir(path)} />
      </div>
      <label className={labelClass}>
        Role
        <select value={role} onChange={(event) => setRole(event.target.value)} className={inputClass}>
          <option value="">Default ({project?.default_role || (dir.trim() || project ? "builder" : "lead")})</option>
          {(roles.data ?? []).map((info) => (
            <option key={info.name} value={info.name} title={info.summary}>
              {info.name}
            </option>
          ))}
        </select>
      </label>
      <label className={labelClass}>
        Done when
        <input value={doneWhen} onChange={(event) => setDoneWhen(event.target.value)} placeholder="tests pass and the README says how" className={inputClass} />
      </label>
      <label className={labelClass}>
        Engine
        <select value={engine} onChange={(event) => setEngine(event.target.value)} className={inputClass}>
          <option value="claude">Claude</option>
          <option value="codex">Codex</option>
          <option value="agy">Antigravity (agy)</option>
        </select>
      </label>
      {project && sandboxed && (
        <label className={labelClass}>
          Sandbox
          <select aria-label="Sandbox" value={sandbox} onChange={(event) => setSandbox(event.target.value === "off" ? "off" : "")} className={inputClass}>
            <option value="">The project's setting</option>
            <option value="off">Off for this job (runs on host)</option>
          </select>
        </label>
      )}
      <EngineNote engine={engine} className="sm:col-span-2" />
    </div>
  );
}
