// Menus: ActionMenu drops its items under a button ("More", "..."); ContextMenu puts the same items
// at the pointer on a right-click (useContextMenu), a desktop shortcut for what a button already
// reaches. Both close on Escape and on a press outside.
import type { LucideIcon } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState, type CSSProperties, type MouseEvent, type ReactNode, type RefObject } from "react";
import { createPortal } from "react-dom";
import { cn } from "../../lib/cn";
import { Button } from "./Button";

export interface MenuEntry {
  icon: LucideIcon;
  label: string;
  onSelect: () => void;
  danger?: boolean;
}

function useDismiss(open: boolean, rootRef: RefObject<HTMLElement | null>, close: () => void) {
  const closeRef = useRef(close);
  useEffect(() => {
    closeRef.current = close;
  });
  useEffect(() => {
    if (!open) return;
    const onPointer = (event: PointerEvent) => {
      if (!rootRef.current?.contains(event.target as Node)) closeRef.current();
    };
    const onKey = (event: KeyboardEvent) => event.key === "Escape" && closeRef.current();
    document.addEventListener("pointerdown", onPointer);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("pointerdown", onPointer);
      document.removeEventListener("keydown", onKey);
    };
  }, [open, rootRef]);
}

function MenuList({ label, items, close, className, style, ref }: { label: string; items: MenuEntry[]; close: () => void; className?: string; style?: CSSProperties; ref?: RefObject<HTMLDivElement | null> }) {
  return (
    <div ref={ref} role="menu" aria-label={label} style={style}
      onKeyDown={event => {
        if (!["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) return;
        const buttons = Array.from(event.currentTarget.querySelectorAll("button"));
        const index = buttons.indexOf(document.activeElement as HTMLButtonElement);
        const step = event.key === "ArrowDown" ? 1 : -1;
        const next = event.key === "Home" ? 0 : event.key === "End" ? buttons.length - 1 : (index + step + buttons.length) % buttons.length;
        event.preventDefault();
        event.stopPropagation();
        buttons[next]?.focus();
      }}
      className={cn("z-40 max-h-[calc(100dvh-1rem)] w-56 overflow-y-auto rounded-md border border-border bg-surface py-1 text-body shadow-xl", className)}>
      {items.map(({ icon: Icon, label: text, onSelect, danger }) => (
        <button
          key={text}
          type="button"
          role="menuitem"
          onClick={() => {
            close();
            onSelect();
          }}
          className={cn("flex min-h-11 w-full items-center gap-2 px-3 text-left text-sm hover:bg-hover focus-visible:bg-hover md:min-h-9", danger && "border-t border-border text-danger")}
        >
          <Icon className="h-4 w-4 shrink-0 text-muted" aria-hidden />
          <span className="min-w-0 truncate">{text}</span>
        </button>
      ))}
    </div>
  );
}

interface ActionMenuProps {
  /** The menu's accessible name, and the button's when it has no text. */
  label: string;
  icon: LucideIcon;
  /** The button's text; without it the button is the icon alone. */
  children?: ReactNode;
  items: MenuEntry[];
  disabled?: boolean;
  /** Which edge of the button the menu lines up with. */
  align?: "left" | "right";
}

export function ActionMenu({ label, icon, children, items, disabled, align = "left" }: ActionMenuProps) {
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);
  useDismiss(open, rootRef, () => setOpen(false));
  return (
    <div ref={rootRef} className="relative">
      <Button
        compact
        variant="ghost"
        icon={icon}
        aria-label={children ? undefined : label}
        title={children ? undefined : label}
        className={children ? undefined : "min-w-11 md:min-w-7"}
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        disabled={disabled}
      >
        {children}
      </Button>
      {open && <MenuList label={label} items={items} close={() => setOpen(false)} className={cn("absolute top-full mt-1", align === "left" ? "left-0" : "right-0")} />}
    </div>
  );
}

export interface Point {
  x: number;
  y: number;
}

/** Where a right-click asked for a menu, or null. A touch screen's long press is left alone. */
export function useContextMenu() {
  // undefined until first use. Actions can mount lazily and keep their
  // confirmation sheets alive after the menu itself has been dismissed.
  const [at, setAt] = useState<Point | null>();
  const onContextMenu = (event: MouseEvent) => {
    if (event.shiftKey || window.matchMedia?.("(pointer: coarse)").matches) return;
    event.preventDefault();
    setAt({ x: event.clientX, y: event.clientY });
  };
  return { at: at ?? null, used: at !== undefined, openAt: setAt, onContextMenu, close: () => setAt(null) };
}

export function ContextMenu({ at, label, items, onClose }: { at: Point; label: string; items: MenuEntry[]; onClose: () => void }) {
  const ref = useRef<HTMLDivElement>(null);
  useDismiss(true, ref, onClose);
  // Kept on screen: a click near the right or bottom edge opens the menu inwards. The first item
  // takes focus, so the Menu key or Shift+F10 opens something the keyboard can use.
  useLayoutEffect(() => {
    const menu = ref.current;
    if (!menu) return;
    menu.style.left = `${Math.max(0, Math.min(at.x, window.innerWidth - menu.offsetWidth - 4))}px`;
    menu.style.top = `${Math.max(0, Math.min(at.y, window.innerHeight - menu.offsetHeight - 4))}px`;
    menu.querySelector("button")?.focus();
  }, [at]);
  return createPortal(<MenuList ref={ref} label={label} items={items} close={onClose} className="fixed" style={{ left: at.x, top: at.y }} />, document.body);
}
