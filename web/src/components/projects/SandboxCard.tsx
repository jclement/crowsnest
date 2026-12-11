// SandboxCard: a project's sandboxed workers (DESIGN.md 25.2), experimental and off by default.
// With the switch on, the project's Claude workers run in one Docker Sandboxes VM of the
// project's own; leads, reviewers and the orchestrator stay on the Mac. When sbx is not ready the
// card is one line saying why, with the command that fixes it.
import { Box } from "lucide-react";
import { useState } from "react";
import type { ProjectSandbox } from "../../lib/sandbox";
import { useProjectSandbox, useSetProjectSandbox } from "../../lib/queries";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { useToast } from "../ui/toast-context";

export function SandboxCard({ projectId }: { projectId: number }) {
  const query = useProjectSandbox(projectId);
  const data = query.data;
  const key = data ? [data.enabled, data.hosts, data.cpus, data.memory, data.prepare].join("|") : "loading";
  return (
    <Card
      aria-label="Sandbox"
      title={
        <>
          <Box className="h-4 w-4" aria-hidden />
          Sandbox <span className="rounded bg-warning/15 px-1 text-[10px] font-medium uppercase text-warning">experimental</span>
        </>
      }
    >
      {data && !data.available ? (
        <p className="text-xs text-muted" data-testid="sandbox-unavailable">
          {data.status?.detail ?? "Docker Sandboxes (sbx) is not installed."}{" "}
          {data.status?.fix && <code className="font-mono text-body">{data.status.fix}</code>}
        </p>
      ) : (
        <SandboxForm key={key} projectId={projectId} data={data} loading={query.isPending} />
      )}
    </Card>
  );
}

function SandboxForm({ projectId, data, loading }: { projectId: number; data?: ProjectSandbox; loading: boolean }) {
  const save = useSetProjectSandbox(projectId);
  const toast = useToast();
  const [enabled, setEnabled] = useState(data?.enabled ?? false);
  const [hosts, setHosts] = useState(data?.hosts ?? "");
  const [cpus, setCpus] = useState(data?.cpus ? String(data.cpus) : "");
  const [memory, setMemory] = useState(data?.memory ?? "");
  const [prepare, setPrepare] = useState(data?.prepare ?? "");
  const notReady = data?.status && data.status.state !== "ready";
  return (
    <form
      className="flex flex-col gap-2 text-xs"
      onSubmit={(event) => {
        event.preventDefault();
        save.mutate(
          { enabled, hosts, cpus: Number(cpus) || 0, memory: memory.trim(), prepare },
          {
            onSuccess: () => toast.show({ tone: "success", title: "Saved" }),
            onError: (error) => toast.show({ tone: "danger", title: "Not saved", description: error.message }),
          },
        );
      }}
    >
      {notReady && (
        <p role="status" className="rounded border border-warning/40 bg-warning/10 p-2 text-body" data-testid="sandbox-not-ready">
          {data?.status?.detail} {data?.status?.fix && <code className="font-mono">{data.status.fix}</code>} A sandboxed job will not start until this is fixed; it never falls back
          to running on your Mac.
        </p>
      )}
      <label className="flex items-start gap-2">
        <input type="checkbox" aria-label="Run workers in a sandbox" checked={enabled} onChange={(event) => setEnabled(event.target.checked)} className="mt-0.5" />
        <span className="text-muted">
          <span className="text-body">Run workers in a sandbox</span>: the project's Claude workers, and crowsnest's checks of their work, run in one
          VM of the project's own{data?.vm ? <> (<code className="font-mono">{data.vm}</code>)</> : null}, which stays between jobs so tools installed once
          stay. It protects your Mac: the VM has no SSH agent, no access to your home folder or other repositories, and production hosts are blocked. It
          does not keep the project's jobs or checks apart from each other. Workers commit unsigned; Land signs the merge. Only you can turn it off for one
          job.
        </span>
      </label>
      <label className="flex flex-col gap-0.5">
        <span className="text-muted">Pre-approved hosts, one per line (others ask you with a card; production hosts are always refused)</span>
        <textarea aria-label="Pre-approved hosts" value={hosts} onChange={(event) => setHosts(event.target.value)} rows={3} placeholder="registry.npmjs.org"
          className="rounded border border-border bg-surface px-2 py-1 font-mono text-body" />
      </label>
      <label className="flex flex-col gap-0.5">
        <span className="text-muted">Prepare script, run once when the project's VM is made (empty: none; the first agent can install tools too)</span>
        <textarea aria-label="Sandbox prepare script" value={prepare} onChange={(event) => setPrepare(event.target.value)} rows={2}
          placeholder="curl https://mise.run | sh" className="rounded border border-border bg-surface px-2 py-1 font-mono text-body" />
      </label>
      <div className="flex flex-wrap items-end gap-2">
        <label className="flex flex-col gap-0.5">
          <span className="text-muted">CPUs</span>
          <input aria-label="Sandbox CPUs" inputMode="numeric" value={cpus} onChange={(event) => setCpus(event.target.value)}
            placeholder={String(data?.default_cpus ?? "")} className="h-9 w-20 rounded border border-border bg-surface px-2 text-body" />
        </label>
        <label className="flex flex-col gap-0.5">
          <span className="text-muted">Memory</span>
          <input aria-label="Sandbox memory" value={memory} onChange={(event) => setMemory(event.target.value)} placeholder={data?.default_memory ?? "8g"}
            className="h-9 w-20 rounded border border-border bg-surface px-2 text-body" />
        </label>
        <Button compact variant="primary" type="submit" disabled={save.isPending || loading}>
          Save
        </Button>
      </div>
      <p className="text-muted">
        Caps apply when the VM is made. A new host applies at once; a removed one stays allowed in the running VM until it goes. The review gate's
        reviewer still runs on your Mac and may run the job's tests there.
      </p>
    </form>
  );
}
