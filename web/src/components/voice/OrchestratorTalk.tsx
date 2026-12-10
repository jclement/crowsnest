// Push to talk to the orchestrator from any view (DESIGN.md 13.6): hold Option+Space (Ctrl+Space
// off a Mac), speak, let go. It is Chat's push to talk (the same state machine, recorder, hold
// listeners and status) with a fixed target, and the status in a strip floating at the bottom of
// the window. It floats, rather than taking a row of the layout, because a row would resize an
// open terminal, and every program in it, on each press. It sits above sheets, where the chord
// works too.
//
// On Chat the same keys belong to its composer, which talks to the conversation on screen, so the
// chord is off there. AppFrame mounts this once beside the frame, so moving to another view (the
// full-screen diff included) does not drop what is being said.
import { useVoiceComposerOnScreen } from "../../lib/voice/composerPresence";
import { useQueryClient } from "@tanstack/react-query";
import { useNavigate, useRouterState } from "@tanstack/react-router";
import { useCallback } from "react";
import { endpoints, queryKeys } from "../../lib/api";
import { chatStateOf } from "../../lib/conversation";
import { useOrchestrator } from "../../lib/conversation-queries";
import { isMacPlatform } from "../../lib/hotkeys";
import { CHAT_ORCHESTRATOR as ORCHESTRATOR } from "../../lib/projects";
import { useMe } from "../../lib/queries";
import { useHoldToTalk } from "../../lib/voice/holdToTalk";
import { usePushToTalk, type PushToTalk } from "../../lib/voice/recorder";
import { canTalkTo, insecureNotice, micSupport, unsupportedNotice } from "../../lib/voice/support";
import { isOrchestratorTalkChord } from "../../lib/voice/talkKeys";
import { useToast } from "../ui/toast-context";
import { VoiceStatus } from "./VoiceStatus";

/** A newer talk toast replaces the last one. */
const TOAST_KEY = "orchestrator-talk";

/** The chord and its strip, on every view but Chat and where a chat's composer is on screen; nothing without voice. */
export function OrchestratorTalk() {
  const voice = useMe().data?.features.voice ?? false;
  const onChat = useRouterState({ select: (state) => state.location.pathname === "/home" });
  // A chat's composer on screen (a lead's tab on its project's page) owns the keys there.
  const composer = useVoiceComposerOnScreen();
  const navigate = useNavigate();
  const openChat = useCallback(() => void navigate({ to: "/home", search: { view: "chat" } }), [navigate]);
  return voice ? <OrchestratorTalkStrip enabled={!onChat && !composer} openChat={openChat} /> : null;
}

export function OrchestratorTalkStrip({ enabled, openChat }: { enabled: boolean; openChat: () => void }) {
  const toast = useToast();
  const queryClient = useQueryClient();
  const orchestrator = useOrchestrator();
  const send = useCallback(
    async (text: string) => {
      try {
        const result = await endpoints.prompt(ORCHESTRATOR, { text, voice: true });
        toast.show({
          key: TOAST_KEY,
          tone: "success",
          title: result.queued ? "Queued for the orchestrator" : "Sent to the orchestrator",
          description: result.queued ? "It is mid-turn and reads this when the turn ends." : undefined,
          action: { label: "Open Chat", onClick: openChat },
        });
      } finally {
        void queryClient.invalidateQueries({ queryKey: queryKeys.agent(ORCHESTRATOR) });
        void queryClient.invalidateQueries({ queryKey: queryKeys.orchestrator });
      }
    },
    [toast, queryClient, openChat],
  );
  const ptt = usePushToTalk(send, { target: ORCHESTRATOR });
  // Without a microphone, or an orchestrator to hear it, a press explains why instead of starting.
  const guarded: PushToTalk = {
    ...ptt,
    press: (source) => {
      const support = micSupport();
      if (support !== "ok") {
        toast.show({ key: TOAST_KEY, tone: "warning", title: "No microphone here", description: support === "insecure" ? insecureNotice : unsupportedNotice });
        return;
      }
      if (orchestrator.data && !canTalkTo(chatStateOf(orchestrator.data.state))) {
        toast.show({
          key: TOAST_KEY,
          tone: "warning",
          title: "The orchestrator can't take a message now",
          description: orchestrator.data.state === "disabled" ? "It is off on this server." : "Chat says what it needs.",
          action: { label: "Open Chat", onClick: openChat },
        });
        return;
      }
      ptt.press(source);
    },
  };
  useHoldToTalk(guarded, enabled, { starts: (event) => isOrchestratorTalkChord(event, isMacPlatform()), exclusive: true });

  if (ptt.state.phase === "idle") return null;
  return (
    <section
      aria-label="Talk to the orchestrator"
      data-testid="orchestrator-talk"
      data-phase={ptt.state.phase}
      // Above the bottom nav on a phone; centred, clear of the toasts at the right, from md.
      className="fixed inset-x-3 bottom-[calc(env(safe-area-inset-bottom)+4rem)] z-50 mx-auto flex max-w-md flex-col gap-1 rounded-md border border-border bg-surface p-2 shadow-lg md:bottom-4"
    >
      <p className="px-1 text-2xs font-medium text-muted">To the orchestrator</p>
      <VoiceStatus ptt={ptt} />
    </section>
  );
}
