// What can be done to a project, wherever it is offered: the page header (Archive and the "..."
// menu), the Details tab's Project card, and a right-click on its row. One hook holds the actions
// and their sheets, so every door asks the same question before closing or archiving.
import { Archive, ArchiveRestore, CircleStop, Pencil } from "lucide-react";
import { useState, type ReactNode } from "react";
import type { ProjectView } from "../../lib/projects";
import { useUpdateProject } from "../../lib/queries";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { ContextMenu, useContextMenu, type MenuEntry, type Point } from "../ui/Menu";
import { useToast } from "../ui/toast-context";
import { CloseProjectSheet } from "./CloseProjectSheet";
import { DeleteProjectButton, EditProjectSheet } from "./ProjectSheets";

/** Render `sheets` wherever the actions are offered. onEdit uses the page's own Edit sheet. */
export function useProjectActions(project: ProjectView, onEdit?: () => void) {
  // Which question the sheet asks; it keeps its last one while it closes.
  const [ending, setEnding] = useState<{ archive: boolean; open: boolean }>({ archive: false, open: false });
  const [editing, setEditing] = useState(false);
  const update = useUpdateProject(project.slug);
  const toast = useToast();
  const edit = onEdit ?? (() => setEditing(true));
  const close = () => setEnding({ archive: false, open: true });
  const archive = () => setEnding({ archive: true, open: true });
  // mutateAsync: unarchiving takes the row (and this hook) away before mutate's callbacks would run.
  const unarchive = () =>
    void update
      .mutateAsync({ archived: false })
      .then(() => toast.show({ tone: "success", title: `${project.name} unarchived` }))
      .catch((error: Error) => toast.show({ tone: "danger", title: "Not unarchived", description: error.message }));
  const items: MenuEntry[] = [
    { icon: Pencil, label: "Edit project", onSelect: edit },
    { icon: CircleStop, label: "Close project", onSelect: close },
    project.archived
      ? { icon: ArchiveRestore, label: "Unarchive project", onSelect: unarchive }
      : { icon: Archive, label: "Archive project", onSelect: archive },
  ];
  const sheets = (
    <>
      <CloseProjectSheet project={project} archive={ending.archive} open={ending.open} onClose={() => setEnding((now) => ({ ...now, open: false }))} />
      {!onEdit && <EditProjectSheet project={project} open={editing} onClose={() => setEditing(false)} />}
    </>
  );
  return { items, edit, close, archive, unarchive, pending: update.isPending, sheets };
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
        <ActionRow text="Stops its lead and jobs and closes its Spaces, after showing you what is running and what is not saved. Files stay.">
          <Button compact icon={CircleStop} onClick={actions.close}>
            Close project
          </Button>
        </ActionRow>
        {project.archived ? (
          <ActionRow text="Brings it back into the tree, able to take work again.">
            <Button compact icon={ArchiveRestore} onClick={actions.unarchive} disabled={actions.pending}>
              Unarchive project
            </Button>
          </ActionRow>
        ) : (
          <ActionRow text="Closes it, takes it out of the tree and gives it no more work. Jobs and history are kept; you can unarchive it.">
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
  return (
    <>
      <div onContextMenu={menu.onContextMenu}>{children}</div>
      {/* Mounted only once asked for, so a list of rows costs nothing; it stays for its sheets. */}
      {menu.used && <RowActions project={project} at={menu.at} onClose={menu.close} />}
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
