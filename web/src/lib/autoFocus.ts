// mayAutoFocus: whether a view may move the cursor into its own input by itself (a chat tab
// opening puts the cursor in its message box). Never while the person is typing in another field,
// never behind a modal dialog the input is not in, and never on a touch screen, where a focused
// field pops the keyboard up over the conversation unasked. Not when a tab has the focus either,
// so ← and → keep moving between tabs (Terminal, Conversation) after the arrow reached a chat.
import { COARSE_POINTER_QUERY } from "./media";

function editable(element: Element | null): boolean {
  if (!(element instanceof HTMLElement)) return false;
  if (element.isContentEditable) return true;
  if (element instanceof HTMLTextAreaElement || element instanceof HTMLSelectElement) return true;
  if (element instanceof HTMLInputElement) return !["button", "checkbox", "radio", "submit", "reset", "range", "color", "file"].includes(element.type);
  return false;
}

export function mayAutoFocus(target: HTMLElement): boolean {
  if (typeof window.matchMedia === "function" && window.matchMedia(COARSE_POINTER_QUERY).matches) return false;
  const active = document.activeElement;
  if (active && active !== target && editable(active)) return false;
  if (active instanceof Element && active.closest('[role="tab"], [role="tablist"]')) return false;
  for (const dialog of document.querySelectorAll('[role="dialog"][aria-modal="true"], dialog[open]')) {
    if (!dialog.contains(target)) return false;
  }
  return true;
}
