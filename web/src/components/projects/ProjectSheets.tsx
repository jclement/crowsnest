// The sheets that make and change a project (DESIGN.md 21.1): New project (the directory picker,
// a name from the directory) and Edit project (the same form, plus archive and unarchive).
// Archiving stops the project's lead; an archived project takes no work until unarchived. An
// archived project holding no work can be deleted (q_55): its folder on disk is never touched.
import { Archive, ArchiveRestore, Trash2 } from "lucide-react";
import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { endpoints, queryKeys } from "../../lib/api";
import { deletesText, type ProjectInput, type ProjectView } from "../../lib/projects";
import { useBrowsePlaces, useCreateProject, useDeleteProject, useProjectDeletePreview, useUpdateProject } from "../../lib/queries";
import { tildePath } from "../../lib/browse";
import { Button } from "../ui/Button";
import { Sheet } from "../ui/Sheet";
import { useToast } from "../ui/toast-context";
import { ProjectForm, type ProjectExtras } from "./ProjectForm";

interface NewProjectSheetProps {
  open: boolean;
  onClose: () => void;
  onCreated?: (project: ProjectView) => void;
  /** Open the folder picker as the sheet opens. */
  browse?: boolean;
  /** Make a project from a herdr Space (DESIGN.md 12.12): its folder and name to start from, and the Space the project takes over. */
  space?: { workspaceId: string; dir: string; name: string };
}

export function NewProjectSheet({ open, onClose, onCreated, browse, space }: NewProjectSheetProps) {
  const create = useCreateProject();
  // The folder as the picker showed it: ~ for home (R10: three lines of temporary path in a toast).
  const home = useBrowsePlaces(open).data?.home;
  const toast = useToast();
  const queryClient = useQueryClient();
  const submit = (input: ProjectInput, extras: ProjectExtras) =>
    create.mutate({
      ...input,
      trust_folder: extras.trustFolder,
      ...(extras.trustFolder && extras.codexFingerprint !== undefined ? { codex_fingerprint: extras.codexFingerprint } : {}),
      ...(extras.trustFolder && extras.agyFingerprint !== undefined ? { agy_fingerprint: extras.agyFingerprint } : {}),
      ...(space ? { workspace_id: space.workspaceId } : {}),
    }, {
      onSuccess: (project) => {
        toast.show({ tone: "success", title: `Project ${project.name} created`, description: tildePath(project.dir, home) });
        const trustProblem = (project.trust ?? []).find((result) => result.status === "failed" || (result.status === "skipped" && result.agent === "claude"));
        if (trustProblem) {
          toast.show({
            tone: "warning",
            title: "Its folder was not marked trusted",
            description: `${trustProblem.detail ?? trustProblem.status}. Its first agent will ask in its terminal; the question comes to you as a card.`,
          });
        }
        if (project.space_note) toast.show({ tone: "warning", title: "Its Space stayed as it was", description: project.space_note });
        create.reset();
        onClose();
        onCreated?.(project);
        // A check command other than the one found by itself is the project's acceptance setting.
        if (extras.checkCommand && extras.checkCommand !== extras.detectedCheck) {
          endpoints
            .setProjectAccept(project.id, { check_command: extras.checkCommand, budget_usd: 0, budget_minutes: 0 })
            .then(() => queryClient.invalidateQueries({ queryKey: queryKeys.projectAccept(project.id) }))
            .catch((error: unknown) => toast.show({ tone: "danger", title: "The check command was not saved", description: error instanceof Error ? error.message : String(error) }));
        }
      },
    });
  const close = () => {
    create.reset();
    onClose();
  };
  return (
    <Sheet open={open} onClose={close} title={space ? "Make a project" : "New project"} size="md">
      {open && (
        <ProjectForm
          submitLabel="Create project"
          pending={create.isPending}
          error={create.error?.message}
          onSubmit={submit}
          onCancel={close}
          startBrowsing={browse}
          initial={space ? { dir: space.dir, name: space.name } : undefined}
        />
      )}
    </Sheet>
  );
}

export function EditProjectSheet({ project, open, onClose }: { project: ProjectView; open: boolean; onClose: () => void }) {
  const update = useUpdateProject(project.slug);
  const toast = useToast();
  const submit = (input: ProjectInput) =>
    update.mutate(input, {
      onSuccess: (saved) => {
        toast.show({ tone: "success", title: `${saved.name} saved` });
        update.reset();
        onClose();
      },
    });
  const close = () => {
    update.reset();
    onClose();
  };
  return (
    <Sheet open={open} onClose={close} title={`Edit ${project.name}`} size="md">
      {open && <ProjectForm project={project} submitLabel="Save" pending={update.isPending} error={update.error?.message} onSubmit={submit} onCancel={close} />}
    </Sheet>
  );
}

/** Archive (with a confirmation: it stops the lead) or unarchive. */
export function ArchiveButton({ project }: { project: ProjectView }) {
  const [confirming, setConfirming] = useState(false);
  const update = useUpdateProject(project.slug);
  const toast = useToast();
  const set = (archived: boolean) =>
    update.mutate(
      { archived },
      {
        onSuccess: () => {
          setConfirming(false);
          toast.show({ tone: "success", title: archived ? `${project.name} archived` : `${project.name} unarchived` });
        },
        onError: (error) => toast.show({ tone: "danger", title: "Not changed", description: error.message }),
      },
    );
  if (project.archived) {
    return (
      <Button compact variant="ghost" icon={ArchiveRestore} onClick={() => set(false)} disabled={update.isPending}>
        Unarchive
      </Button>
    );
  }
  if (!confirming) {
    return (
      <Button compact variant="ghost" icon={Archive} onClick={() => setConfirming(true)}>
        Archive
      </Button>
    );
  }
  return (
    <span className="flex flex-wrap items-center gap-2 text-xs text-body">
      Archive {project.name}? Its lead stops and it takes no work until unarchived.
      <Button compact variant="danger" onClick={() => set(true)} disabled={update.isPending}>
        Archive
      </Button>
      <Button compact variant="ghost" onClick={() => setConfirming(false)}>
        Keep it
      </Button>
    </span>
  );
}

/**
 * Delete an archived project (j_125 plan, step 10; q_55). Offered only when it holds no work: no
 * unfinished job, open question or pending approval, and no worktree on disk; otherwise it says
 * why. It removes the project and its jobs' records, schedules, pages, instructions and lead state,
 * and never its folder. It asks once more, saying what goes and that the folder stays.
 */
export function DeleteProjectButton({ project }: { project: ProjectView }) {
  const [confirming, setConfirming] = useState(false);
  const preview = useProjectDeletePreview(project.slug, project.archived);
  const remove = useDeleteProject(project.slug);
  const home = useBrowsePlaces(confirming).data?.home;
  const toast = useToast();
  const navigate = useNavigate();
  if (!project.archived || !preview.data) return null;
  if (!preview.data.allowed) {
    return <p className="text-xs text-muted">Delete is offered once it holds no work: {preview.data.why}.</p>;
  }
  if (!confirming) {
    return (
      <Button compact variant="ghost" icon={Trash2} onClick={() => setConfirming(true)}>
        Delete project
      </Button>
    );
  }
  return (
    <div role="alertdialog" aria-label={`Confirm delete of ${project.name}`} className="rounded border border-danger/40 bg-danger/10 p-2 text-sm">
      <p className="text-body">
        Delete {project.name}: its {deletesText(preview.data.holdings)}, its instructions and its lead's state go. This cannot be undone. Its folder{" "}
        <span className="font-mono">{tildePath(preview.data.dir, home)}</span> stays on disk, untouched.
      </p>
      <div className="mt-2 flex gap-2">
        <Button
          compact
          variant="danger"
          disabled={remove.isPending}
          onClick={() =>
            // mutateAsync: the page unmounts once the project is gone, and mutate's callbacks would not run.
            remove
              .mutateAsync()
              .then(() => {
                toast.show({ tone: "success", title: `${project.name} deleted` });
                void navigate({ to: "/projects" });
              })
              .catch((error: Error) => toast.show({ tone: "danger", title: "Not deleted", description: error.message }))
          }
        >
          Yes, delete it
        </Button>
        <Button compact variant="ghost" onClick={() => setConfirming(false)}>
          Keep it
        </Button>
      </div>
    </div>
  );
}
