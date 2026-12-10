// Arrange mode of the shell's Projects list: each project with Move up and Move down, which work
// by touch, keyboard and VoiceOver, and with a mouse a row can also be dragged onto another's
// place. No touch drag: it would fight the list's own scrolling. Each move saves at once
// (useReorderProjects).
import { ArrowDown, ArrowUp, GripVertical } from "lucide-react";
import { useLayoutEffect, useRef, useState } from "react";
import { cn } from "../../lib/cn";
import { useMediaQuery } from "../../lib/media";
import { moveId, moveOnto } from "../../lib/projectOrder";
import { useReorderProjects } from "../../lib/queries";
import { IconButton } from "../ui/Button";

export function ProjectArrange({ projects }: { projects: { id: number; name: string }[] }) {
  const reorder = useReorderProjects();
  const buttons = useRef(new Map<string, HTMLButtonElement>());
  const list = useRef<HTMLOListElement>(null);
  const pressed = useRef<{ id: number; step: -1 | 1 } | null>(null);
  const [announced, setAnnounced] = useState("");
  const ids = projects.map((project) => project.id);
  const order = ids.join(",");
  const mouse = useMediaQuery("(pointer: fine)");
  const [dragged, setDragged] = useState<number | null>(null);
  const [over, setOver] = useState<number | null>(null);

  // Moving a row drops its button's focus (and an end disables it): put focus back on the button
  // pressed, or the row's other one, so a keyboard user can keep going. Only focus that was lost:
  // a later change (a rollback, another device) must not pull it from wherever the user is now.
  useLayoutEffect(() => {
    const last = pressed.current;
    const focused = document.activeElement;
    if (!last || (focused && focused !== document.body && !list.current?.contains(focused))) return;
    const same = buttons.current.get(`${last.id}:${last.step}`);
    const target = same && !same.disabled ? same : buttons.current.get(`${last.id}:${-last.step}`);
    target?.focus();
  }, [order]);

  const save = (project: { id: number; name: string }, next: number[]) => {
    setAnnounced(`${project.name} moved to ${next.indexOf(project.id) + 1} of ${next.length}`);
    reorder.mutate(next);
  };
  const move = (project: { id: number; name: string }, step: -1 | 1) => {
    const next = moveId(ids, project.id, step);
    if (next === ids) return;
    pressed.current = { id: project.id, step };
    save(project, next);
  };
  const endDrag = () => {
    setDragged(null);
    setOver(null);
  };
  const drop = (target: number) => {
    const project = projects.find((candidate) => candidate.id === dragged);
    endDrag();
    if (!project) return;
    const next = moveOnto(ids, project.id, target);
    if (next === ids) return;
    pressed.current = null;
    save(project, next);
  };
  const button = (project: { id: number; name: string }, step: -1 | 1, disabled: boolean) => (
    <IconButton
      ref={(element) => {
        const key = `${project.id}:${step}`;
        if (element) buttons.current.set(key, element);
        else buttons.current.delete(key);
      }}
      icon={step === -1 ? ArrowUp : ArrowDown}
      label={`Move ${project.name} ${step === -1 ? "up" : "down"}`}
      disabled={disabled}
      onClick={() => move(project, step)}
    />
  );

  return (
    <>
      <ol ref={list} aria-label="Arrange projects" className="flex flex-col">
        {projects.map((project, index) => (
          <li
            key={project.id}
            draggable={mouse}
            onDragStart={(event) => {
              event.dataTransfer.effectAllowed = "move";
              event.dataTransfer.setData("text/plain", project.name); // Firefox starts no drag without data
              setDragged(project.id);
            }}
            onDragOver={(event) => {
              if (dragged === null) return;
              event.preventDefault();
              setOver(project.id);
            }}
            onDrop={(event) => {
              event.preventDefault();
              drop(project.id);
            }}
            onDragEnd={endDrag}
            className={cn(
              "flex min-h-11 items-center gap-1 rounded pl-2 text-sm text-body",
              mouse && "cursor-grab",
              dragged === project.id && "opacity-50",
              over === project.id && dragged !== project.id && "bg-selected",
            )}
          >
            {mouse && <GripVertical className="h-3.5 w-3.5 shrink-0 text-muted" aria-hidden />}
            <span className="min-w-0 flex-1 truncate">{project.name}</span>
            {button(project, -1, index === 0)}
            {button(project, 1, index === projects.length - 1)}
          </li>
        ))}
      </ol>
      <p role="status" className="sr-only">
        {announced}
      </p>
    </>
  );
}
