// What can be done to a project, wherever it is offered: the page header (Archive and the "..."
// menu), the Details tab's Project card, and a right-click on its row. One hook holds the actions
// and their sheets, so every door asks the same question before archiving.
import { Archive, ArchiveRestore, Pencil } from "lucide-react";
import { useState, type ReactNode } from "react";
import type { ProjectView } from "../../lib/projects";
import { useUpdateProject } from "../../lib/queries";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { ContextMenu, useContextMenu, type MenuEntry, type Point } from "../ui/Menu";
import { Sheet } from "../ui/Sheet";
import { useToast } from "../ui/toast-context";
import { DeleteProjectButton, EditProjectSheet } from "./ProjectSheets";

/** Render `sheets` wherever the actions are offered. onEdit uses the page's own Edit sheet. */
export function useProjectActions(project: ProjectView, onEdit?: () => void) {
  const [confirming, setConfirming] = useState(false);
  const [editing, setEditing] = useState(false);
  const update = useUpdateProject(project.slug);
  const toast = useToast();
  // mutateAsync: archiving takes the row (and this hook) away before mutate's callbacks would run.
  const set = (archived: boolean) =>
    update
      .mutateAsync({ archived })
      .then(() => {
        setConfirming(false);
        toast.show({ tone: "success", title: `${project.name} ${archived ? "archived" : "unarchived"}` });
      })
      .catch((error: Error) => toast.show({ tone: "danger", title: archived ? "Not archived" : "Not unarchived", description: error.message }));
  const edit = onEdit ?? (() => setEditing(true));
  const archive = () => setConfirming(true);
  const unarchive = () => void set(false);
  const items: MenuEntry[] = [
    { icon: Pencil, label: "Edit project", onSelect: edit },
    project.archived
      ? { icon: ArchiveRestore, label: "Unarchive project", onSelect: unarchive }
      : { icon: Archive, label: "Archive project", onSelect: archive },
  ];
  const sheets = (
    <>
      <Sheet open={confirming} onClose={() => setConfirming(false)} title={`Archive ${project.name}?`} size="md">
        <div className="flex flex-col gap-4 p-4">
          <p className="text-sm text-body">Its lead stops and it takes no work until unarchived. Its jobs, history and instructions are kept.</p>
          <div className="flex justify-end gap-2">
            <Button variant="ghost" onClick={() => setConfirming(false)}>
              Cancel
            </Button>
            <Button variant="danger" onClick={() => void set(true)} disabled={update.isPending}>
              {update.isPending ? "Working…" : "Archive"}
            </Button>
          </div>
        </div>
      </Sheet>
      {!onEdit && <EditProjectSheet project={project} open={editing} onClose={() => setEditing(false)} />}
    </>
  );
  return { items, edit, archive, unarchive, pending: update.isPending, sheets };
}

/** The Details tab's last card: each action with a line saying what it does. */
export function ProjectActionsCard({ project, onEdit }: { project: ProjectView; onEdit: () => void }) {
  const actions = useProjectActions(project, onEdit);
  return (
    <Card title="Project" aria-label="Project settings">
      <div className="flex flex-col gap-3">
        <ActionRow text="Change its name, folder, description and the defaults its jobs get.">
          <Button compact icon={Pencil} onClick={actions.edit}>
            Edit project
          </Button>
        </ActionRow>
        {project.archived ? (
          <ActionRow text="Brings it back into the tree, able to take work again.">
            <Button compact icon={ArchiveRestore} onClick={actions.unarchive} disabled={actions.pending}>
              Unarchive project
            </Button>
          </ActionRow>
        ) : (
          <ActionRow text="Stops its lead and takes no more work. Jobs and history are kept; you can unarchive it.">
            <Button compact icon={Archive} onClick={actions.archive}>
              Archive project
            </Button>
          </ActionRow>
        )}
        {project.archived && (
          <ActionRow text="Removes the project and its records for good. Its folder on disk is not touched.">
            <DeleteProjectButton project={project} />
          </ActionRow>
        )}
      </div>
      {actions.sheets}
    </Card>
  );
}

function ActionRow({ text, children }: { text: string; children: ReactNode }) {
  return (
    <div className="flex flex-col items-start gap-1">
      {children}
      <p className="text-xs text-muted">{text}</p>
    </div>
  );
}

/** A project's row anywhere: a right-click offers its actions (a shortcut; each is also on its page). */
export function ProjectRightClick({ project, children }: { project: ProjectView; children: ReactNode }) {
  const menu = useContextMenu();
  const [used, setUsed] = useState(false);
  return (
    <>
      <div
        onContextMenu={(event) => {
          setUsed(true);
          menu.onContextMenu(event);
        }}
      >
        {children}
      </div>
      {/* Mounted only once asked for, so a list of rows costs nothing; it stays for its sheets. */}
      {used && <RowActions project={project} at={menu.at} onClose={menu.close} />}
    </>
  );
}

function RowActions({ project, at, onClose }: { project: ProjectView; at: Point | null; onClose: () => void }) {
  const actions = useProjectActions(project);
  return (
    <>
      {at && <ContextMenu at={at} label={`${project.name} actions`} items={actions.items} onClose={onClose} />}
      {actions.sheets}
    </>
  );
}
