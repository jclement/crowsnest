// LeadControls: a project's lead, as a card on the project page (DESIGN.md 21.2): its state, model
// and Remote Control (Open in Claude, or where to find it, 7.10). One row of what you reach for —
// Chat with it (or Start it), its terminal, the changes — and a More menu for the rest: Poke now,
// Restart and New conversation (both confirmed, as the orchestrator's are), Stop lead, and Archive
// the project (Jeff, 2026-12-03: eight buttons in a wrap was too many). An archived project's lead
// cannot start.
import { useNavigate } from "@tanstack/react-router";
import { Archive, BellRing, MessageSquare, MessageSquarePlus, MoreHorizontal, Play, RotateCw, Square, SquareTerminal, FileDiff, type LucideIcon } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { pokeToast, type PokeResult } from "../../lib/journal";
import { leadAgentName, leadChip, leadConfirmations, leadRunning, type LeadAction, type ProjectView } from "../../lib/projects";
import { useLeadAction, useUpdateProject } from "../../lib/queries";
import { OpenInClaude } from "../remote/OpenInClaude";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { Chip } from "../ui/Chip";
import { Sheet } from "../ui/Sheet";
import { useToast } from "../ui/toast-context";

type Confirmable = "restart" | "new" | "stop" | "archive";

const doneWords: Record<Exclude<LeadAction, "poke">, string> = {
  start: "Lead started",
  stop: "Lead stopped",
  restart: "Lead restarted",
  new: "New conversation started",
};

export function LeadControls({ project }: { project: ProjectView }) {
  const lead = project.lead;
  const running = leadRunning(lead);
  const chip = leadChip(lead);
  const action = useLeadAction(project.slug);
  const toast = useToast();
  const navigate = useNavigate();
  const [confirming, setConfirming] = useState<Confirmable | null>(null);
  const update = useUpdateProject(project.slug);
  const words = {
    ...leadConfirmations(project.name),
    archive: {
      title: `Archive ${project.name}?`,
      body: "Its lead stops and it takes no work until unarchived. Its jobs, history and instructions are kept.",
      button: "Archive",
    },
  };

  const archive = () =>
    update.mutate(
      { archived: true },
      {
        onSuccess: () => {
          setConfirming(null);
          toast.show({ tone: "success", title: `${project.name} archived` });
        },
        onError: (error) => toast.show({ tone: "danger", title: "Not archived", description: error.message }),
      },
    );
  const confirm = (which: Confirmable) => (which === "archive" ? archive() : run(which));

  const run = (which: LeadAction) =>
    action.mutate(which, {
      onSuccess: (result) => {
        setConfirming(null);
        toast.show(which === "poke" ? pokeToast(result as PokeResult) : { tone: "success", title: doneWords[which] });
      },
      onError: (error) => toast.show({ tone: "danger", title: "The lead did not change", description: error.message }),
    });

  return (
    <Card
      title={
        <>
          Lead
          <Chip tone={chip.tone}>
            <span data-testid="lead-state">{chip.label}</span>
          </Chip>
        </>
      }
      actions={<span className="font-mono text-2xs text-muted">{lead.name || leadAgentName(project.slug)}</span>}
    >
      <div className="flex flex-col gap-2 text-xs">
        <p className="text-body">
          The lead is a standing Claude for this project: it holds jobs given "to the lead", plans, and hands work to job agents.
          {lead.model && (
            <>
              {" "}
              Model <span className="font-mono text-heading">{lead.model}</span>.
            </>
          )}
        </p>
        {lead.detail && <p className="text-warning">{lead.detail}</p>}
        <div className="flex flex-wrap items-center gap-1.5">
          {running ? (
            <Button compact variant="primary" icon={MessageSquare} onClick={() => void navigate({ to: "/projects/$slug", params: { slug: project.slug }, search: { view: "chat" } })}>
              Chat with lead
            </Button>
          ) : (
            <Button compact variant="primary" icon={Play} onClick={() => run("start")} disabled={action.isPending || project.archived}>
              {action.isPending && action.variables === "start" ? "Starting…" : "Start lead"}
            </Button>
          )}
          {running && <OpenInClaude status={lead} />}
          {running && lead.pane_id && (
            <Button compact variant="ghost" icon={SquareTerminal} onClick={() => void navigate({ to: "/agents", search: { agent: lead.pane_id, view: "terminal" } })}>
              Terminal
            </Button>
          )}
          <Button compact variant="ghost" icon={FileDiff} onClick={() => void navigate({ to: "/diff", search: { project: project.slug } })}>
            Changes
          </Button>
          {!project.archived && (
            <MoreMenu
              items={[
                ...(running
                  ? [
                      { icon: BellRing, label: "Poke now", onSelect: () => run("poke") },
                      { icon: RotateCw, label: "Restart", onSelect: () => setConfirming("restart") },
                      { icon: MessageSquarePlus, label: "New conversation", onSelect: () => setConfirming("new") },
                      { icon: Square, label: "Stop lead", onSelect: () => setConfirming("stop") },
                    ]
                  : [{ icon: MessageSquare, label: "Chat with lead", onSelect: () => void navigate({ to: "/projects/$slug", params: { slug: project.slug }, search: { view: "chat" } }) }]),
                { icon: Archive, label: "Archive project", onSelect: () => setConfirming("archive"), danger: true },
              ]}
              disabled={action.isPending || update.isPending}
            />
          )}
        </div>
        {project.archived && <p className="text-muted">Archived projects take no work; unarchive it to start its lead.</p>}
      </div>
      <Sheet open={confirming !== null} onClose={() => setConfirming(null)} title={confirming ? words[confirming].title : ""} size="md">
        {confirming && (
          <div className="flex flex-col gap-4 p-4">
            <p className="text-sm text-body">{words[confirming].body}</p>
            <div className="flex justify-end gap-2">
              <Button variant="ghost" onClick={() => setConfirming(null)}>
                Cancel
              </Button>
              <Button variant="danger" onClick={() => confirm(confirming)} disabled={action.isPending || update.isPending}>
                {action.isPending || update.isPending ? "Working…" : words[confirming].button}
              </Button>
            </div>
          </div>
        )}
      </Sheet>
    </Card>
  );
}

interface MenuEntry {
  icon: LucideIcon;
  label: string;
  onSelect: () => void;
  danger?: boolean;
}

/** The lead card's More menu: the less-used actions, out of the main row. */
function MoreMenu({ items, disabled }: { items: MenuEntry[]; disabled?: boolean }) {
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const onPointer = (event: PointerEvent) => {
      if (!rootRef.current?.contains(event.target as Node)) setOpen(false);
    };
    const onKey = (event: KeyboardEvent) => event.key === "Escape" && setOpen(false);
    document.addEventListener("pointerdown", onPointer);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("pointerdown", onPointer);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);
  return (
    <div ref={rootRef} className="relative">
      <Button compact variant="ghost" icon={MoreHorizontal} aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen(!open)} disabled={disabled}>
        More
      </Button>
      {open && (
        <div role="menu" aria-label="Lead actions" className="absolute left-0 top-full z-40 mt-1 w-56 overflow-hidden rounded-md border border-border bg-surface py-1 text-body shadow-xl">
          {items.map(({ icon: Icon, label, onSelect, danger }) => (
            <button
              key={label}
              type="button"
              role="menuitem"
              onClick={() => {
                setOpen(false);
                onSelect();
              }}
              className={`flex min-h-11 w-full items-center gap-2 px-3 text-left text-sm hover:bg-hover md:min-h-9 ${danger ? "border-t border-border text-danger" : ""}`}
            >
              <Icon className="h-4 w-4 text-muted" aria-hidden />
              {label}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
