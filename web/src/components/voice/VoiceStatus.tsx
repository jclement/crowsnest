// What push to talk is doing, shown above Chat's message box and in the orchestrator strip on
// every other view: starting the microphone, recording with elapsed time against the five-minute
// cap (a warning in the last 30 s; at the cap the recording stops and is sent), transcribing, the
// transcript for 1.5 s with Cancel and Send now, or what went wrong.
import { Loader2, X } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { cn } from "../../lib/cn";
import { MAX_RECORDING_MS, formatElapsed, nearLimit } from "../../lib/voice/ptt";
import type { PushToTalk } from "../../lib/voice/recorder";
import { Banner } from "../ui/Banner";
import { Button } from "../ui/Button";

export function VoiceStatus({ ptt }: { ptt: PushToTalk }) {
  const { state } = ptt;
  const elapsed = useElapsed(state.phase === "recording" ? state.startedAt : null);

  switch (state.phase) {
    case "idle":
      return null;
    case "error":
      return (
        <Banner tone="danger" role="alert" className="rounded" action={<Button compact variant="ghost" icon={X} onClick={ptt.dismiss} aria-label="Dismiss" />}>
          {state.message}
        </Banner>
      );
    case "starting":
      return (
        <StatusRow tone="muted" testId="voice-status">
          <Loader2 aria-hidden className="h-4 w-4 animate-spin" />
          <span className="flex-1">Starting the microphone…</span>
          <Button compact variant="ghost" icon={X} onClick={ptt.cancel}>
            Cancel
          </Button>
        </StatusRow>
      );
    case "recording": {
      const warn = nearLimit(elapsed);
      const left = Math.max(0, MAX_RECORDING_MS - elapsed);
      return (
        <StatusRow tone={warn ? "warning" : "danger"} testId="voice-status">
          <span aria-hidden className="h-2.5 w-2.5 shrink-0 animate-pulse rounded-full bg-danger" />
          <span className="min-w-0 flex-1">
            <span className="font-medium">Recording</span>{" "}
            <span className="font-mono tabular-nums" data-testid="recording-elapsed">
              {formatElapsed(elapsed)} / {formatElapsed(MAX_RECORDING_MS)}
            </span>
            {warn ? (
              <span className="ml-1.5 font-medium" role="alert" data-testid="recording-limit-warning">
                Stops and sends in {formatElapsed(left + 999)}
              </span>
            ) : (
              <span className="ml-1.5 text-muted">{state.mode === "lock" ? "Tap the mic to send." : "Let go to send."}</span>
            )}
          </span>
          <Button compact variant="ghost" icon={X} onClick={ptt.cancel} aria-label="Cancel recording">
            <span className="hidden sm:inline">Cancel</span>
          </Button>
        </StatusRow>
      );
    }
    case "uploading":
      return (
        <StatusRow tone="muted" testId="voice-status">
          <Loader2 aria-hidden className="h-4 w-4 animate-spin" />
          <span>Transcribing…</span>
        </StatusRow>
      );
    case "review":
    case "sending":
      return (
        <div role="status" aria-live="polite" className="flex min-h-11 items-center gap-2 rounded border border-accent/40 bg-accent/5 px-3 py-1.5">
          <div className="min-w-0 flex-1">
            <p className="text-2xs font-medium uppercase tracking-wide text-accent">{state.phase === "review" ? "Sending what you said…" : "Sending…"}</p>
            {/* Five minutes of speech is about 5 KB: it scrolls here, so Cancel stays on screen. */}
            <p className="max-h-[30vh] overflow-y-auto break-words text-sm text-heading" data-testid="voice-transcript">
              {state.text}
            </p>
          </div>
          {state.phase === "review" && (
            <span className="flex shrink-0 gap-1">
              <Button compact variant="ghost" icon={X} onClick={ptt.cancel}>
                Cancel
              </Button>
              <Button compact variant="primary" onClick={ptt.sendNow}>
                Send now
              </Button>
            </span>
          )}
        </div>
      );
  }
}

function StatusRow({ tone, testId, children }: { tone: "muted" | "danger" | "warning"; testId: string; children: ReactNode }) {
  return (
    <div
      role="status"
      aria-live="polite"
      data-testid={testId}
      className={cn(
        "flex min-h-11 items-center gap-2 rounded border px-3 py-1 text-xs md:min-h-9",
        tone === "danger" && "border-danger/40 bg-danger/5 text-heading",
        tone === "warning" && "border-warning bg-warning/10 text-heading",
        tone === "muted" && "border-border bg-surface-raised text-muted",
      )}
    >
      {children}
    </div>
  );
}

function useElapsed(startedAt: number | null): number {
  const [now, setNow] = useState(() => performance.now());
  useEffect(() => {
    if (startedAt === null) return;
    const timer = window.setInterval(() => setNow(performance.now()), 250);
    return () => window.clearInterval(timer);
  }, [startedAt]);
  return startedAt === null ? 0 : Math.max(0, now - startedAt);
}
