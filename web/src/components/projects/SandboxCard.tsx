// SandboxCard: a project's sandboxed workers (DESIGN.md 25.2), experimental and off by default.
// With the switch on, the project's Claude workers run in one Docker Sandboxes VM of the
// project's own; leads, reviewers and the orchestrator stay on the host. When sbx is not ready the
// card is one line saying why, with the command that fixes it.
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { api, queryKeys } from "../../lib/api";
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
  const cache = useQueryClient();
  const refresh = useMutation({
    mutationFn: (rebuild: boolean) => api<ProjectSandbox>("/projects/" + projectId + "/sandbox" + (rebuild ? "/rebuild" : "?refresh=1"), {method: rebuild ? "POST" : "GET"}),
    onSuccess: (view) => cache.setQueryData(queryKeys.projectSandbox(projectId), view),
  });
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
      <div className="mb-2 flex flex-wrap items-center gap-2 text-xs text-muted">
        <span>{data?.enabled ? "Enabled" : data ? "Off" : query.isError ? "Settings unavailable" : "Checking…"}</span>
        {data?.runtime && <span>{data.runtime} · {data.live ?? 0} active</span>}
        <Button compact disabled={refresh.isPending} onClick={() => refresh.mutate(false)}>Check again</Button>
        {data?.exists && <Button compact disabled={!!data.live || refresh.isPending} onClick={() => {
          if (window.confirm("Remove this idle VM and its installed tools? The next worker will create a fresh VM and run setup.")) refresh.mutate(true);
        }}>Rebuild VM</Button>}
        {refresh.isError && <p role="alert">{refresh.error.message}</p>}
      </div>
      {!data ? null : !data.available ? (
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
            onSuccess: (view) => toast.show({ tone: "success", title: view.runtime ? "Saved · " + view.runtime : "Saved" }),
            onError: (error) => toast.show({ tone: "danger", title: "Not saved", description: error.message }),
          },
        );
      }}
    >
      {notReady && (
        <p role="status" className="rounded border border-warning/40 bg-warning/10 p-2 text-body" data-testid="sandbox-not-ready">
          {data?.status?.detail} {data?.status?.fix && <code className="font-mono">{data.status.fix}</code>} A sandboxed job will not start until this is fixed; it never falls back
          to running on the host.
        </p>
      )}
      <label className="flex items-start gap-2">
        <input type="checkbox" aria-label="Run workers in a sandbox" checked={enabled} onChange={(event) => setEnabled(event.target.checked)} className="mt-0.5" />
        <span className="text-muted">
          <span className="text-body">Run workers in a sandbox</span>: the project's Claude workers, and crowsnest's checks of their work, run in one
          VM of the project's own{data?.vm ? <> (<code className="font-mono">{data.vm}</code>)</> : null}, which stays between jobs so tools installed once
          stay. The VM has no SSH agent, no access to your home folder or other repositories, and production hosts are blocked. It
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
        Caps apply when the VM is made. Added hosts are requested immediately. A removed one stays allowed in the running VM until it goes. The review gate's
        reviewer still runs on the host and may run the job's tests there.
      </p>
    </form>
  );
}
