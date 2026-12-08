// Which key presses start push to talk, as pure functions of the event, so every rule is tested
// without a microphone (talkKeys.test.ts). lib/voice/holdToTalk.ts listens and runs the hold.
import { focusContext } from "../hotkeys";

export type TalkKeyInput = Pick<KeyboardEvent, "code" | "metaKey" | "ctrlKey" | "altKey" | "shiftKey" | "target">;

/** Whether a key event's target is inside a dialog or menu, whose own buttons Space must work. */
function inDialog(target: EventTarget | null): boolean {
  return target instanceof Element && !!target.closest("[role=dialog],[role=menu],[role=listbox]");
}

/**
 * Chat's keys: Space outside a text field, and Option or Ctrl+Space inside one too. Neither in a
 * dialog or menu.
 */
export function isChatTalkKey(event: TalkKeyInput): boolean {
  if (event.code !== "Space" || event.metaKey || inDialog(event.target)) return false;
  return event.altKey || event.ctrlKey || !focusContext(event.target, false).typing;
}

/**
 * Chat's held key inside a text field: plain Space, no modifier, in a field inside `within` (the
 * composer), which types a space when tapped and talks once held (holdToTalk.ts, FIELD_HOLD_MS).
 */
export function isChatFieldHoldKey(event: TalkKeyInput, within: Element | null): boolean {
  if (event.code !== "Space" || event.metaKey || event.ctrlKey || event.altKey || event.shiftKey) return false;
  if (!within || !(event.target instanceof Node) || !within.contains(event.target) || inDialog(event.target)) return false;
  return focusContext(event.target, false).typing;
}

/**
 * The chord that talks to the orchestrator from any view: exactly Option+Space on a Mac and
 * Ctrl+Space elsewhere, wherever focus is (a text field, a dialog, a terminal). Exactly, because
 * it is taken even from a terminal: no other combination may be (AltGr reads as Ctrl+Alt).
 */
export function isOrchestratorTalkChord(event: TalkKeyInput, mac: boolean): boolean {
  if (event.code !== "Space" || event.metaKey || event.shiftKey) return false;
  return mac ? event.altKey && !event.ctrlKey : event.ctrlKey && !event.altKey;
}
