// Composer: the box a message to an agent is typed in (DESIGN.md 7.3 and 12). Enter sends on a
// desktop (Shift+Enter for a new line); on a phone Enter is a new line and the button sends.
// While the agent works, a send is queued by Claude and the composer says so. When the agent is
// at a dialog the box is replaced by a note pointing at the dialog, because typed text would land
// in the dialog. A draft typed at the terminal stops the send until the human says to append.
// Files (DESIGN.md 8.6) come by paste (a screenshot; a long text becomes a file), by a drop on
// the box or on the whole conversation pane, or by the paperclip; a send waits for their uploads.
// Opening or switching a chat puts the cursor in the box (once per target, when it can take text),
// unless mayAutoFocus says the person is busy elsewhere or on a touch screen; Escape in an empty
// box gives the cursor back to the page.
// Unsent text is kept per conversation (lib/drafts.ts), so leaving and coming back finds it.
import { Send, SquareTerminal } from "lucide-react";
import { useCallback, useEffect, useId, useRef, useState, type FormEvent, type KeyboardEvent, type MutableRefObject, type ReactNode } from "react";
import { ApiError } from "../../lib/api";
import { mayAutoFocus } from "../../lib/autoFocus";
import type { ChatState, DraftDetail, PromptResult } from "../../lib/conversation";
import { useSendPrompt } from "../../lib/conversation-queries";
import { isSending, startSend, useDraft, useInterruptedSend, useSendingDraft } from "../../lib/drafts";
import { DESKTOP_QUERY, useMediaQuery } from "../../lib/media";
import { AttachButtons, AttachmentTray, DropOverlay } from "../attach/AttachmentTray";
import { uploadHold, useAttachments, useFileDrop, usePasteToAttach } from "../attach/useAttachments";
import { Banner } from "../ui/Banner";
import { Button } from "../ui/Button";
import { useToast } from "../ui/toast-context";

/** The textarea grows with its text up to this height, then scrolls. */
const MAX_INPUT_PX = 200;

export interface ComposerProps {
  /** The API target: a pane id, or "orchestrator". */
  target: string;
  /** The conversation the unsent text is kept under, where the target does not outlive it (a
   * lead's pane id changes when it restarts); the target otherwise. */
  draftKey?: string;
  agentName: string;
  state: ChatState;
  /** Called after a successful send (the conversation scrolls to the bottom). */
  onSent?: (result: PromptResult) => void;
  /** Shown as "Open terminal" when the agent needs the terminal; omitted inside the Fleet panel. */
  onOpenTerminal?: () => void;
  /** A control beside the Send button (Chat's microphone). */
  accessory?: ReactNode;
  /** A second hint after the keyboard one (Chat's "hold Space to talk"), desktop only. */
  extraHint?: ReactNode;
  /**
   * Set when the surrounding pane is the drop target (the whole conversation): the composer puts
   * its "add files" here, and the pane shows the overlay. Without it the composer is the target.
   */
  dropHandleRef?: MutableRefObject<((files: File[]) => void) | null>;
}

export function Composer({ target, draftKey = target, agentName, state, onSent, onOpenTerminal, accessory, extraHint, dropHandleRef }: ComposerProps) {
  const [text, setText] = useDraft(draftKey);
  const [draft, setDraft] = useState<DraftDetail | null>(null);
  const [queued, setQueued] = useState(false);
  const send = useSendPrompt(target);
  // Outside the component: a box reopened during a send must not send the same text again.
  const sending = useSendingDraft(draftKey);
  const interrupted = useInterruptedSend(draftKey);
  const toast = useToast();
  const desktop = useMediaQuery(DESKTOP_QUERY);
  const inputRef = useRef<HTMLTextAreaElement>(null);
  const formRef = useRef<HTMLFormElement>(null);
  const hintId = useId();
  const attachments = useAttachments();
  const insertText = useCallback((pasted: string) => {
    const input = inputRef.current;
    const start = input?.selectionStart ?? Number.MAX_SAFE_INTEGER;
    const end = input?.selectionEnd ?? start;
    setText((current) => current.slice(0, start) + pasted + current.slice(end));
  }, [setText]);
  const onPaste = usePasteToAttach(attachments, insertText);
  const dropping = useFileDrop(formRef, attachments.add, attachments.enabled && !dropHandleRef);
  useEffect(() => {
    if (!dropHandleRef) return;
    dropHandleRef.current = attachments.enabled ? attachments.add : null;
    return () => {
      dropHandleRef.current = null;
    };
  }, [dropHandleRef, attachments.enabled, attachments.add]);

  // "Queued" lasts until the agent is ready again, which is when Claude reads it. Adjusted
  // during render (React's pattern for state that follows a prop) rather than in an effect.
  const [seenState, setSeenState] = useState(state);
  if (seenState !== state) {
    setSeenState(state);
    if (state === "idle") setQueued(false);
  }

  // The target whose box has already been offered the cursor: a chat that opens or switches gets
  // it once, as soon as the box can take text (it waits while the agent starts or sits at a notice).
  const offeredFocus = useRef<string | null>(null);
  const canType = !(state === "blocked" || state === "needs_terminal" || state === "off" || state === "failed" || state === "starting");
  useEffect(() => {
    const input = inputRef.current;
    if (!canType || !input || offeredFocus.current === target) return;
    offeredFocus.current = target;
    if (mayAutoFocus(input)) input.focus({ preventScroll: true });
  }, [target, canType]);

  useEffect(() => {
    const input = inputRef.current;
    if (!input) return;
    input.style.height = "auto";
    input.style.height = `${Math.min(input.scrollHeight, MAX_INPUT_PX)}px`;
  }, [text, canType]);

  if (state === "blocked" || state === "needs_terminal" || state === "off" || state === "failed") {
    return <ComposerNotice state={state} agentName={agentName} onOpenTerminal={onOpenTerminal} />;
  }

  const hold = uploadHold(attachments);
  const hasContent = !!text.trim() || attachments.ids.length > 0;
  const submit = (force = false) => {
    if (!hasContent || hold || isSending(draftKey)) return;
    const settle = startSend(draftKey, text);
    // mutateAsync: the reply may come after the box has gone (the reader moved on), and the sent
    // text must still leave the kept draft, or it comes back and is sent twice.
    void send.mutateAsync({ text, force_over_draft: force, ...(attachments.ids.length > 0 ? { attachments: attachments.ids } : {}) }).then(
      (result) => {
        settle(true);
        attachments.clear();
        setDraft(null);
        setQueued(result.queued);
        if (!result.started && result.note) toast.show({ tone: "warning", title: "Sent, but not picked up yet", description: result.note });
        onSent?.(result);
      },
      (error: Error) => {
        settle(false);
        if (error instanceof ApiError && error.code === "DRAFT") {
          setDraft((error.detail as DraftDetail | undefined) ?? { input_found: true, present: true, text: "" });
          return;
        }
        toast.show({ tone: "danger", title: "Not sent", description: error.message });
      },
    );
  };

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    submit();
  };

  const onKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    // Escape in an empty box lets go of the cursor, so the one-key shortcuts (g j, ?, Space) work.
    if (event.key === "Escape" && !text && !event.nativeEvent.isComposing) {
      event.currentTarget.blur();
      return;
    }
    if (event.key !== "Enter" || event.shiftKey || event.nativeEvent.isComposing || !desktop) return;
    event.preventDefault();
    submit();
  };

  const starting = state === "starting";
  return (
    <form ref={formRef} onSubmit={onSubmit} className="relative flex flex-col gap-1.5" aria-label={`Message ${agentName}`}>
      <DropOverlay active={dropping} />
      <AttachmentTray attachments={attachments} />
      {draft && (
        <Banner
          tone="warning"
          role="alert"
          action={
            <span className="flex gap-1">
              <Button compact variant="warning" onClick={() => submit(true)} disabled={sending}>
                Send anyway
              </Button>
              <Button compact variant="ghost" onClick={() => setDraft(null)}>
                Cancel
              </Button>
            </span>
          }
        >
          <span className="min-w-0">
            Someone typed a draft at the terminal{draft.text ? <>: <q className="font-mono">{draft.text}</q></> : null}. Sending appends to it.
          </span>
        </Banner>
      )}
      <div className="flex flex-col gap-2 md:flex-row md:items-end">
        <textarea
          ref={inputRef}
          value={text}
          onChange={(event) => setText(event.target.value)}
          onKeyDown={onKeyDown}
          onPaste={onPaste}
          rows={1}
          disabled={starting}
          aria-label={`Message to ${agentName}`}
          aria-describedby={hintId}
          placeholder={starting ? "Starting…" : `Message ${agentName}…`}
          className="min-h-11 min-w-0 flex-1 resize-none order-2 rounded border border-border-strong bg-surface px-3 py-2.5 md:order-1 text-sm text-heading placeholder:text-muted focus:border-accent focus:outline-none focus:ring-2 focus:ring-accent/30 disabled:opacity-60 md:min-h-9 md:py-2"
        />
        {/* On a phone the buttons sit in a row above a full-width box; from md up they share the box's row. */}
        <div className="order-1 flex items-center gap-2 md:order-2 md:items-end">
          <AttachButtons attachments={attachments} disabled={starting} />
          {accessory}
          <Button type="submit" variant="primary" icon={Send} disabled={!hasContent || !!hold || sending || starting} aria-label="Send" className="ml-auto min-w-11 md:ml-0 md:min-h-9">
            <span className="hidden md:inline">Send</span>
          </Button>
        </div>
      </div>
      <p id={hintId} className="min-h-4 text-2xs text-muted">
        {hold ? (
          <span className="font-medium text-warning">{hold}</span>
        ) : sending ? (
          "Sending…"
        ) : interrupted ? (
          <span className="font-medium text-warning">The page closed while this was being sent. Check the conversation before sending it again.</span>
        ) : queued ? (
          <span className="font-medium text-accent">Queued: Claude reads it when the current turn ends.</span>
        ) : state === "working" ? (
          "Working. What you send now is queued until this turn ends."
        ) : desktop ? (
          <>
            Enter sends, Shift+Enter adds a line.{extraHint && <> {extraHint}</>}
          </>
        ) : null}
      </p>
    </form>
  );
}

const notices: Record<"blocked" | "needs_terminal" | "off" | "failed", (name: string) => string> = {
  blocked: (name) => `${name} is waiting at a dialog, so nothing can be typed. Answer the dialog first.`,
  needs_terminal: (name) => `${name} is waiting at something in its terminal, so nothing can be typed here. Answer it in the terminal.`,
  off: () => "The orchestrator is off in this server (--no-orchestrator).",
  failed: (name) => `${name} is not running. Restart it from the menu.`,
};

function ComposerNotice({
  state,
  agentName,
  onOpenTerminal,
}: {
  state: keyof typeof notices;
  agentName: string;
  onOpenTerminal?: () => void;
}) {
  const needsTerminal = state === "blocked" || state === "needs_terminal";
  return (
    <Banner
      tone={state === "off" ? "info" : "warning"}
      role="status"
      className="my-1 rounded-md py-2"
      action={
        needsTerminal && onOpenTerminal ? (
          <Button compact icon={SquareTerminal} onClick={onOpenTerminal}>
            {state === "blocked" ? "Answer" : "Open terminal"}
          </Button>
        ) : undefined
      }
    >
      {notices[state](agentName)}
    </Banner>
  );
}
