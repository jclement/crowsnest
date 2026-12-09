// + Agent on a Space's page (DESIGN.md 12.13): start another agent in this Space's folder, with
// its engine and role picked, as a job that does not get a worktree of its own. The server opens
// its tab where its folder is: a worktree's Space for a worktree's folder, the project's Space for
// the project's (layout.Keeper.OpenTab), so herdr shows it where it works.
import { useState, type FormEvent } from "react";
import type { Job } from "../../lib/jobs";
import { useCreateJob, useEngines, useRoles } from "../../lib/queries";
import { Button } from "../ui/Button";
import { Sheet } from "../ui/Sheet";
import { useToast } from "../ui/toast-context";

const fieldClass = "min-h-11 w-full rounded border border-border-strong bg-surface px-2 text-sm text-body md:min-h-8";

export function StartAgentSheet({ open, onClose, dir, projectId, where, onStarted }: { open: boolean; onClose: () => void; dir: string; projectId?: number; where: string; onStarted?: (job: Job) => void }) {
  const roles = useRoles().data ?? [];
  const engines = (useEngines().data ?? []).filter((engine) => engine.installed);
  const create = useCreateJob();
  const toast = useToast();
  const [brief, setBrief] = useState("");
  const [role, setRole] = useState("builder");
  const [engine, setEngine] = useState("claude");
  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (!brief.trim()) return;
    create.mutate(
      { brief: brief.trim(), dir, role, engine, project_id: projectId, to: projectId ? "job" : undefined, isolate: false },
      {
        onSuccess: (job) => {
          toast.show({ tone: "success", title: `Started a ${role} here`, description: job.title });
          setBrief("");
          onStarted?.(job);
          onClose();
        },
        onError: (error: Error) => toast.show({ tone: "danger", title: "No agent started", description: error.message }),
      },
    );
  };
  return (
    <Sheet open={open} onClose={onClose} title={`Start an agent in ${where}`} size="md">
      <form aria-label="Start an agent" onSubmit={submit} className="flex flex-col gap-3">
        <p className="text-2xs text-muted">It works in this Space&apos;s folder, with no worktree of its own, and opens as a tab here.</p>
        <label className="flex flex-col gap-1 text-xs text-muted">
          What should it do?
          <textarea value={brief} onChange={(event) => setBrief(event.target.value)} rows={4} required autoFocus className={`${fieldClass} py-1.5`} />
        </label>
        <div className="grid grid-cols-2 gap-2">
          <label className="flex flex-col gap-1 text-xs text-muted">
            Role
            <select value={role} onChange={(event) => setRole(event.target.value)} className={fieldClass}>
              {(roles.length ? roles.map((candidate) => candidate.name) : ["builder", "reviewer"]).map((name) => (
                <option key={name} value={name}>
                  {name}
                </option>
              ))}
            </select>
          </label>
          <label className="flex flex-col gap-1 text-xs text-muted">
            Engine
            <select value={engine} onChange={(event) => setEngine(event.target.value)} className={fieldClass}>
              {(engines.length ? engines : [{ id: "claude", name: "Claude Code" }]).map((candidate) => (
                <option key={candidate.id} value={candidate.id}>
                  {candidate.name}
                </option>
              ))}
            </select>
          </label>
        </div>
        <Button type="submit" variant="primary" disabled={create.isPending || !brief.trim()}>
          Start agent
        </Button>
      </form>
    </Sheet>
  );
}
