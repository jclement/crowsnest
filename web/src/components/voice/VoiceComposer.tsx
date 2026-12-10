// The Chat composer with a microphone (DESIGN.md 13.1), used when the server has voice on:
//
// - MicButton, beside Send, always there: hold to talk (or tap to lock on, tap again to send). The
//   first press asks for the microphone; nothing else needs switching on first. Push to talk does
//   not need speak mode, and speak mode does not need the microphone.
// - VoiceStatus, above the box while something is happening (VoiceStatus.tsx).
// - Hold Space (lib/voice/holdToTalk.ts): anywhere outside a text field it records for as long as
//   it is held and sends on release; it never scrolls the page or presses a focused button. In the
//   message box a tap still types a space; held past FIELD_HOLD_MS it talks, and the space it typed
//   is taken back. The chord Option+Space (Ctrl+Space off a Mac) talks at once from the box too.
//   On the other views that chord talks to the orchestrator (OrchestratorTalk.tsx); here it talks
//   to the conversation on screen.
import { Loader2, Lock, Mic, MicOff, Square, X } from "lucide-react";
import { useCallback, useRef, useState, type PointerEvent as ReactPointerEvent } from "react";
import { endpoints } from "../../lib/api";
import { cn } from "../../lib/cn";
import { DESKTOP_QUERY, useMediaQuery } from "../../lib/media";
import { useHoldToTalk } from "../../lib/voice/holdToTalk";
import { useClaimVoiceChord } from "../../lib/voice/composerPresence";
import { usePushToTalk, type PushToTalk } from "../../lib/voice/recorder";
import { canTalkTo, insecureNotice, micSupport, unsupportedNotice } from "../../lib/voice/support";
import { isChatFieldHoldKey, isChatTalkKey } from "../../lib/voice/talkKeys";
import { Composer, type ComposerProps } from "../chat/Composer";
import { Banner } from "../ui/Banner";
import { Button } from "../ui/Button";
import { VoiceStatus } from "./VoiceStatus";

/** Whether this is a Mac, for the chord's name (Option on a Mac, Ctrl elsewhere). */
const isMac = typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent);
/** The chord that talks from inside a text field. */
const chordLabel = isMac ? "⌥ Space" : "Ctrl+Space";

export function VoiceComposer(props: ComposerProps) {
  const { target, onSent, state } = props;
  const desktop = useMediaQuery(DESKTOP_QUERY);
  const [notice, setNotice] = useState<string | null>(null);
  const send = useCallback(
    async (text: string) => {
      const result = await endpoints.prompt(target, { text, voice: true });
      onSent?.(result);
    },
    [target, onSent],
  );
  const ptt = usePushToTalk(send, { target });
  const enabled = canTalkTo(state);
  const support = micSupport();
  // Without a microphone a press explains why instead of starting.
  const guarded: PushToTalk = {
    ...ptt,
    press: (source) => {
      if (support !== "ok") {
        setNotice(support === "insecure" ? insecureNotice : unsupportedNotice);
        return;
      }
      setNotice(null);
      ptt.press(source);
    },
  };
  // The talk review (Send now, Cancel) sits above the composer: the tray keeps clear of both.
  const rootRef = useRef<HTMLDivElement>(null);
  useClaimVoiceChord();
  useHoldToTalk(guarded, enabled && desktop, {
    starts: isChatTalkKey,
    startsWhenHeld: (event) => isChatFieldHoldKey(event, rootRef.current),
  });

  return (
    <div ref={rootRef} className="flex flex-col gap-1.5">
      {notice && (
        <Banner tone="warning" icon={MicOff} role="status" className="rounded" action={<Button compact variant="ghost" icon={X} onClick={() => setNotice(null)} aria-label="Dismiss" />}>
          {notice}
        </Banner>
      )}
      <VoiceStatus ptt={ptt} />
      <Composer
        {...props}
        accessory={enabled ? <MicButton ptt={guarded} /> : undefined}
        extraHint={
          enabled ? (
            <span data-testid="space-hint">
              Hold <kbd className="font-mono">Space</kbd> to talk, in the box too (or <kbd className="font-mono">{chordLabel}</kbd>).
            </span>
          ) : undefined
        }
      />
    </div>
  );
}

// ---- The microphone button ---------------------------------------------------------------

function MicButton({ ptt }: { ptt: PushToTalk }) {
  const { state } = ptt;
  const recording = state.phase === "recording";
  const starting = state.phase === "starting";
  const locked = (recording || starting) && state.mode === "lock";
  const busy = state.phase === "uploading" || state.phase === "sending";

  const onPointerDown = (event: ReactPointerEvent<HTMLButtonElement>) => {
    if (event.button !== 0) return;
    event.preventDefault(); // no focus, no text selection, no long-press menu
    event.currentTarget.setPointerCapture?.(event.pointerId);
    ptt.press("pointer");
  };
  const onPointerUp = (event: ReactPointerEvent<HTMLButtonElement>) => {
    event.preventDefault();
    ptt.release();
  };

  const label = locked
    ? "Recording (locked). Tap to send."
    : recording
      ? "Recording. Release to send."
      : starting
        ? "Starting the microphone"
        : busy
          ? "Transcribing"
          : "Hold to talk";

  return (
    <button
      type="button"
      disabled={busy}
      onPointerDown={onPointerDown}
      onPointerUp={onPointerUp}
      onPointerCancel={() => ptt.cancel()}
      onContextMenu={(event) => event.preventDefault()}
      // The keyboard path for a focused mic is Space (useHoldToTalk) or Enter, held.
      onKeyDown={(event) => {
        if (event.key === "Enter" && !event.repeat) {
          event.preventDefault();
          ptt.press("key");
        }
      }}
      onKeyUp={(event) => {
        if (event.key === "Enter") ptt.release();
      }}
      aria-label={label}
      title={`${label} (or hold Space)`}
      aria-pressed={recording || locked}
      data-phase={state.phase}
      data-testid="mic-button"
      className={cn(
        "inline-flex h-11 w-11 shrink-0 touch-none select-none items-center justify-center rounded border transition-colors [-webkit-touch-callout:none] disabled:opacity-50 md:h-9 md:w-9",
        recording || starting ? "border-danger bg-danger text-status-fg" : "border-accent/60 bg-accent/10 text-accent hover:bg-accent/20",
      )}
    >
      {busy || starting ? (
        <Loader2 aria-hidden className="h-4 w-4 animate-spin" />
      ) : locked ? (
        <Lock aria-hidden className="h-4 w-4" />
      ) : recording ? (
        <Square aria-hidden className="h-3.5 w-3.5 fill-current" />
      ) : (
        <Mic aria-hidden className="h-5 w-5 md:h-4 md:w-4" />
      )}
    </button>
  );
}

