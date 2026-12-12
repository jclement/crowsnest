import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, Copy, ExternalLink, Laptop, Plug, Unplug } from "lucide-react";
import { api } from "../lib/api";
import type { Job } from "../lib/jobs";
import { useMe } from "../lib/queries";
import { Button } from "./ui/Button";
import { Sheet } from "./ui/Sheet";
import { useToast } from "./ui/toast-context";

interface PortPolicy { enabled: boolean; excluded: number[] | null }
interface Mapping { name?: string; dir?: string; auto?: boolean; port: number; local?: number; project?: number; error?: string }
interface Status { policy?: PortPolicy; portWarning?: string; id?: string; shell: string; name: string; online: boolean; fallback: boolean; ports: Mapping[]; services: string }
interface Request { policy?: PortPolicy; action: string; code?: string; port?: number; job?: string; enabled?: boolean }
const key = ["connect", "status"];
function useComputer(open: boolean, enabled = true) {
  return useQuery({queryKey: key, queryFn: () => api<Status>("/connect/status"), enabled, refetchInterval: open ? 1750 : 15000, retry: false});
}

export function ProjectPreviews({dir}: {dir: string}) {
  const me = useMe().data;
  const {data} = useComputer(false, !!me?.features?.connect);
  const toast = useToast();
  const open = useMutation({
    mutationFn: (port: number) => api<Status>("/connect/action", {method:"POST",body:{action:"open",port}}),
    onSuccess: view => toast.show({title:"Opened on " + view.name,tone:"success"}),
    onError: err => toast.show({title:err.message,tone:"danger"}),
  });
  if (!me?.features?.connect || !data?.online || !dir) return null;
  const normalize = (path: string) => path.replace(/^\/private(?=\/)/, "").replace(/\/$/, "") + "/";
  return data.ports.filter(p => p.name && p.dir && !p.project && normalize(p.dir).startsWith(normalize(dir))).map(p =>
    <Button key={p.port} compact icon={ExternalLink} disabled={!p.local || open.isPending}
      title={p.error || ("Open on " + data.name + (p.local ? " · 127.0.0.1:" + p.local : ""))}
      onClick={() => open.mutate(p.port)}>
      <span className="max-w-44 truncate">{p.name} · {open.isPending && open.variables===p.port ? "Opening…" : p.local || "…"}</span>
    </Button>
  );
}

export function Preview({job}: {job: Job}) {
  const me = useMe().data;
  const status = useComputer(false, !!me?.features.connect).data;
  const vm = !!job.sandbox;
  const ports = status?.online ? status.ports.filter((p) => vm ? p.project === job.project_id : !p.project) : [];
  return <div className="flex flex-wrap items-center gap-2 text-xs text-muted">
    <span>{vm ? "Project VM · Only synced commits appear in Changes" : (me?.features.name || "Host") + (job.engine === "codex" ? " · Codex sandbox" : "")}</span>
    {me?.features.connect && <Button compact icon={Laptop} onClick={() => window.dispatchEvent(new CustomEvent("crow:connect", {detail: job}))}>
      {ports.length ? "Preview on " + status?.name + " · " + ports.map((p) => (p.name ? p.name+" " : "") + (p.local || "…")).join(", ") : "Preview port"}
    </Button>}
  </div>;
}

export function Connect() {
  const [open, setOpen] = useState(false);
  const [job, setJob] = useState<Job>();
  const toast = useToast();
  const status = useComputer(open);
  const data = status.data;
  useEffect(() => {
    const show = (event: Event) => {setJob((event as CustomEvent<Job>).detail); setOpen(true);};
    window.addEventListener("crow:connect",show);
    return () => window.removeEventListener("crow:connect",show);
  },[]);
  return <>
    <button type="button" className="hidden h-9 max-w-40 items-center gap-1.5 rounded px-2 text-xs hover:bg-chrome-hover md:flex"
      aria-label="Connect computer" aria-haspopup="dialog" onClick={() => {setJob(undefined);setOpen(true);}}>
      <Laptop className="h-4 w-4 shrink-0" aria-hidden />
      {data?.online && <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-success" />}
      <span className="truncate">{data?.online ? data.name : data?.name ? "Reconnecting" : "Connect"}</span>
    </button>
    <Sheet size="md" title="Connect computer" open={open} onClose={() => setOpen(false)}>
      {data ? <ConnectionSheet data={data} job={job} onConnected={() => {
        setOpen(false);
        toast.show({tone:"success", title:"Connected to " + data.name, key:"computer",
          action:{label:"Manage ports", onClick:() => {setJob(job); setOpen(true);}}});
      }} /> : status.isError ? <Button onClick={() => void status.refetch()}>Retry connection status</Button> : <p>Checking connection…</p>}
    </Sheet>
  </>;
}

// Track the transition for this open sheet, across the keyed form's remounts.
// Opening an already connected computer should leave its port controls available.
function ConnectionSheet({data, job, onConnected}: {data: Status; job?: Job; onConnected: () => void}) {
  const previous = useRef(data);
  useEffect(() => {
    const before = previous.current;
    previous.current = data;
    if (data.online && (!before.online || data.id !== before.id || data.name !== before.name)) onConnected();
  }, [data, onConnected]);
  return <Computer key={data.id ?? data.name} data={data} job={job} />;
}

function Computer({ data, job }: {data: Status; job?: Job}) {
  const cache = useQueryClient();
  const toast = useToast();
  const [switching,setSwitching] = useState(false);
  const [code,setCode] = useState("");
  const [port,setPort] = useState("");
  const [exclude,setExclude] = useState("");
  const excluded = data.policy?.excluded ?? [];
  const [windows,setWindows] = useState(() => /Windows/.test(navigator.userAgent));
  const [copying,setCopying] = useState(false);
  const [copied,setCopied] = useState(false);
  const [manual,setManual] = useState("");
  const {origin,protocol,hostname} = window.location;
  const local = ["127.0.0.1","localhost","[::1]"].includes(hostname);
  const download = origin + "/api/v1/connect/download/start";
  const fetchScript = "curl -fsS '" + download + "'";
  const launch = " | sh -s -- '" + origin + "'";
  const command = windows
    ? "& ([scriptblock]::Create((Invoke-RestMethod '" + download + ".ps1'))) '" + origin + "'"
    : fetchScript + launch;
  useEffect(() => {
    if (!copied && !manual) return;
    const timer = window.setTimeout(() => {setCopied(false); setManual("");},120000);
    return () => window.clearTimeout(timer);
  },[copied,manual]);
  const act = useMutation({
    mutationFn: (request: Request) => api<Status>("/connect/action", {method:"POST",body:request}),
    onSuccess: (view,req) => {
      cache.setQueryData(key,view);
      if(req.action==="pair" || req.action==="disconnect"){setSwitching(false);setCode("");}
      if(req.action==="forward")setPort("");
      if(req.action==="port-policy")setExclude("");
      if(req.action==="open")toast.show({title:"Opened on "+view.name,tone:"success"});
    },
  });
  const busy = act.isPending;
  function savePorts(ports: number[], enabled = !!data.policy?.enabled) {
    act.mutate({action:"port-policy", policy:{enabled,excluded:ports}});
  }
  async function copyCommand() {
    setCopying(true);
    setCopied(false);
    setManual("");
    // Start the clipboard operation on the tap so Safari keeps the user gesture.
    const ready = api<{invite:string}>("/connect/action",{method:"POST",body:{action:"invite"}}).then(({invite}) => {
      if (!/^[a-f0-9]{64}$/.test(invite)) throw new Error("Invalid invitation");
      return windows ? command + " '" + invite + "'" :
        "{ printf '%s\\n' 'invite=" + invite + "'; " + fetchScript + "; }" + launch;
    });
    try {
      if (typeof ClipboardItem !== "undefined" && navigator.clipboard?.write) {
        const blob = ready.then((text) => new Blob([text],{type:"text/plain"}));
        await navigator.clipboard.write([new ClipboardItem({"text/plain":blob})]);
      } else {
        const text = await ready;
        await navigator.clipboard.writeText(text);
      }
      setCopied(true);
    } catch {
      try { setManual(await ready); }
      catch { toast.show({tone:"danger",title:"Could not create a command. Try again."}); }
    } finally { setCopying(false); }
  }
  return <div className="flex flex-col gap-4 p-4 text-sm text-body">
    <div className="flex flex-wrap items-center gap-2">
      <Laptop className="h-5 w-5 text-muted" aria-hidden />
      <strong className="min-w-0 flex-1 break-words text-heading">{data.name || "No computer connected"}</strong>
      {data.name && <>
        <span className="text-xs text-muted">{data.online ? "Connected" : "Reconnecting…"}</span>
        <Button compact disabled={busy} icon={Unplug} onClick={() => act.mutate({action:"disconnect"})}>Disconnect</Button>
      </>}
    </div>
    {data.services && <p className="whitespace-pre-line text-xs leading-5 text-muted">{data.services}</p>}
    {data.policy && <section className="flex flex-col gap-2 rounded-md border border-border p-3 text-xs">
      <label className="flex items-center gap-2 font-semibold text-heading">
        <input type="checkbox" checked={data.policy.enabled} disabled={busy} onChange={(e) => savePorts(excluded,e.target.checked)} />
        Automatically forward host ports
      </label>
      <p className="text-muted">Your local TCP listeners on this host, starting at 1024. Sandbox ports stay manual.</p>
      {data.portWarning && <p role="alert" className="text-warning">{data.portWarning}</p>}
      <details>
        <summary className="cursor-pointer text-heading">Excluded on this host · {excluded.length ? excluded.join(", ") : "None"}</summary>
        <p className="mt-2 text-muted">Exclusions persist when you switch computers and stop matching host forwards immediately.</p>
        <div className="my-2 flex flex-wrap gap-1">
          {excluded.map((n) => <Button compact key={n} disabled={busy} onClick={() => savePorts(excluded.filter(p => p !== n))}>Allow {n}</Button>)}
        </div>
        <form className="flex items-center gap-2" onSubmit={(e) => {e.preventDefault();savePorts([...excluded,Number(exclude)]);}}>
          <input aria-label="Host port to exclude" required type="number" min="1024" max="65535" placeholder="5432" value={exclude} onChange={(e) => setExclude(e.target.value)}
            className="h-9 min-w-0 flex-1 rounded border border-border-strong bg-surface px-2 font-mono text-sm text-heading" />
          <Button type="submit" compact disabled={busy || !exclude || excluded.includes(Number(exclude))}>Exclude port</Button>
        </form>
      </details>
    </section>}
    {data.online && <section className="flex flex-col gap-2 rounded-md border border-border p-3">
      <h3 className="font-semibold text-heading">Forwarded ports</h3>
      <details className="text-xs text-muted">
        <summary className="cursor-pointer text-heading">Commands for host terminals</summary>
        <div className="mt-2 grid gap-1.5">
          <code className="select-all break-all text-body">crow preview 5173 --name UI</code>
          <span>Name a forwarded port from the project directory to add an Open button on that project.</span>
          <code className="select-all text-body">crow send report.pdf</code>
          <span>Save a file up to 256 MiB in Downloads after approval.</span>
          <code className="select-all text-body">pwd | pbcopy</code>
          <span>Replace clipboard text on {data.name} after approval. Clipboard contents stay private.</span>
        </div>
      </details>
      {data.ports.map((p) => <div key={p.port} className="flex flex-wrap items-center gap-2 border-b border-border pb-2 text-xs">
        <div className="min-w-0 flex-1">{p.name && <strong className="block break-words text-heading">{p.name}</strong>}<span className="block text-muted">{p.project ? "Project VM #" + p.project : p.auto ? "Host · automatic" : "Host"}</span>
          <span className="font-mono">{p.port} → {p.error || (p.local ? "127.0.0.1:"+p.local : "Connecting…")}</span>
        </div>
        <Button compact icon={ExternalLink} disabled={busy || !p.local} onClick={() => act.mutate({action:"open",port:p.port})}>Open</Button>
        {p.auto ? <Button compact variant="ghost" disabled={busy} onClick={() => savePorts([...excluded,p.port])}>Exclude</Button> :
          <Button compact variant="ghost" disabled={busy} onClick={() => act.mutate({action:"remove",port:p.port})}>Stop</Button>}
      </div>)}
      <form className="flex flex-wrap items-end gap-2" onSubmit={(e) => {e.preventDefault();act.mutate({action:"forward",port:Number(port),job:job?.id});}}>
        <label className="flex min-w-0 flex-1 flex-col gap-1 text-xs text-muted">{job?.sandbox ? "Project VM port · "+job.id : "Host port"}
          <input required type="number" min="1024" max="65535" placeholder="5173" value={port} onChange={(e) => setPort(e.target.value)} className="h-10 rounded border border-border-strong bg-surface px-2 font-mono text-sm text-heading"/>
        </label>
        <Button type="submit" variant="primary" disabled={busy || !port}>Forward</Button>
      </form>
      <p className="text-xs text-muted">{job?.sandbox ? "Listen on 0.0.0.0 inside the VM. " : ""}Open asks {data.name} to launch its browser. Stop closes the mapping.</p>
    </section>}
    {data.name && <Button onClick={() => setSwitching(!switching)}>{switching ? "Cancel switch" : "Switch computer"}</Button>}
    {(!data.name || switching) && <section className="flex flex-col gap-3">
      <h3 className="font-semibold text-heading">Run on your computer</h3>
      <p className="text-xs text-muted">Paste the command in a terminal. Keep it open. Connect resumes after sleep. Press q to quit.</p>
      {local && <p className="text-xs text-warning">This address works on the host only. For a different computer, open Crowsnest at its HTTPS address.</p>}
      {protocol !== "https:" && !local ? <p role="alert">Open Crowsnest over HTTPS to download a client.</p> : <>
        <div className="flex gap-1" role="group" aria-label="Choose terminal">
          {["Mac / Linux","Windows PowerShell"].map((name,i) => (
            <Button key={name} compact variant={windows === !!i ? "secondary" : "ghost"} aria-pressed={windows === !!i}
              disabled={copying} onClick={() => {setWindows(!!i);setCopied(false);setManual("");}}>{name}</Button>
          ))}
        </div>
        <Button variant="primary" disabled={copying} icon={copied ? Check : Copy} onClick={() => void copyCommand()}>
          {copying ? "Creating command…" : copied ? "Copied · create another" : "Copy one-time command"}
        </Button>
        <p className="text-xs text-muted">Valid for two minutes. Anyone with this command can pair once{data.name ? " and replace " + data.name : ""}. It may stay in shell history. Copying again expires the previous command.</p>
        {manual && <div className="flex flex-col gap-1"><label htmlFor="manual-connect">Copy this one-time command manually</label>
          <textarea id="manual-connect" readOnly onFocus={(e)=>e.target.select()} className="h-24 rounded border border-border bg-surface p-2 font-mono text-xs" value={manual}/></div>}
        <details className="text-xs">
          <summary className="cursor-pointer font-medium text-heading">Use a pairing code instead</summary>
          <code className="my-2 block select-all break-all rounded border border-border bg-surface p-2 text-xs">{command}</code>
          <form className="flex flex-col gap-2" onSubmit={(e) => {e.preventDefault();act.mutate({action:"pair",code:code.trim()});}}>
            <label className="flex flex-col gap-2 font-semibold text-heading">Enter the code from that terminal
              <input value={code} required autoCapitalize="none" autoComplete="off" pattern="[0-9a-fA-F]{12}" placeholder="12 characters" onChange={(e) => setCode(e.target.value.trim())} className="h-11 rounded border border-border-strong bg-surface px-3 font-mono text-sm font-normal" />
            </label>
            <p className="text-xs text-muted">Only enter a code from your own computer. Pairing moves previews there. That computer will ask before opening URLs, reading 1Password values or approving SSH logins.</p>
            <Button type="submit" variant="primary" disabled={busy || code.length!==12} icon={Plug}>{data.name ? "Replace "+data.name : "Connect"}</Button>
          </form>
        </details>
      </>}
    </section>}
    {data.shell && <details className="text-xs text-muted">
      <summary className="cursor-pointer font-medium text-heading">Use Connect in an existing host terminal</summary>
      <p className="my-2">New managed panes get the shims automatically. SSH hosts with IdentityAgent none ignore this socket. Run this once in an older shell to use this computer for SSH, op and web links. This replaces the SSH agent for this shell.</p>
      <code className="block break-all rounded border border-border p-2">{data.shell}</code>
    </details>}
    <label className="flex items-start gap-2 text-xs text-muted">
      <input type="checkbox" checked={data.fallback} disabled={busy} onChange={(e) => act.mutate({action:"fallback",enabled:e.target.checked})}/>
      Use the host’s own op when unpaired, until the server restarts. Denials never fall back.
    </label>
    {busy && <p role="status">{act.variables.action==="open" ? "Waiting for approval on "+data.name+"…" : "Updating…"}</p>}
    {act.isError && <p role="alert" className="break-words text-danger">{act.error.message}</p>}
  </div>;
}
