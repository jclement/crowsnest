// An agent's optional name and voice (DESIGN.md 12.13), from its tab: "Name…" opens a sheet where
// the agent gets a name (its tab and chat title, found by ⌘K, said first when it speaks: "Bob
// here, …", and pointed out to the orchestrator when a message mentions it) and, for the
// orchestrator and a project's lead with talk mode on, its own voice with a Preview. Both are off
// until set; clearing the name puts the tab back to what it does.
import { Loader2, Play, Tag } from "lucide-react";
import { useState, type FormEvent } from "react";
import { endpoints } from "../../lib/api";
import { useAgentNames, useAgentVoices, useMe, useSetAgentName, useSetAgentVoice } from "../../lib/queries";
import { player } from "../../lib/voice/player";
import { useVoiceSettings, useVoices } from "../../lib/voice/settings";
import { Button } from "../ui/Button";
import { Sheet } from "../ui/Sheet";
import { useToast } from "../ui/toast-context";

/** A standing agent: the orchestrator or a project's lead, the ones with a voice of their own. */
const standing = (agent: string) => agent === "orchestrator" || agent.startsWith("lead-");

const fieldClass = "min-h-11 w-full min-w-0 rounded border border-border-strong bg-surface px-2 text-sm text-body md:min-h-8";

export function AgentIdentityButton({ agent, title }: { agent: string; title: string }) {
  const [open, setOpen] = useState(false);
  if (!agent) return null;
  return (
    <>
      <Button compact variant="ghost" icon={Tag} onClick={() => setOpen(true)} aria-haspopup="dialog" aria-label={`Name and voice: ${title}`} title="Give this agent a name (and a voice)">
        Name
      </Button>
      <Sheet open={open} onClose={() => setOpen(false)} title={`Name and voice: ${title}`} size="md">
        {open && <IdentityForm agent={agent} onDone={() => setOpen(false)} />}
      </Sheet>
    </>
  );
}

function IdentityForm({ agent, onDone }: { agent: string; onDone: () => void }) {
  const names = useAgentNames();
  const setName = useSetAgentName();
  const toast = useToast();
  const [name, setNameText] = useState(() => names.data?.[agent] ?? "");
  const voiceOn = (useMe().data?.features.voice ?? false) && standing(agent);
  const save = (event: FormEvent) => {
    event.preventDefault();
    setName.mutate(
      { agent, name: name.trim() },
      {
        onSuccess: () => {
          toast.show({ tone: "success", title: name.trim() ? `Named ${name.trim()}` : "Name taken away" });
          onDone();
        },
        onError: (error: Error) => toast.show({ tone: "danger", title: "Not saved", description: error.message }),
      },
    );
  };
  return (
    <div className="flex flex-col gap-4 p-4">
      <form aria-label="Agent name" onSubmit={save} className="flex flex-col gap-2">
        <label className="flex flex-col gap-1 text-xs text-muted">
          Name (optional)
          <input value={name} onChange={(event) => setNameText(event.target.value)} maxLength={24} placeholder="Bob" autoFocus className={fieldClass} />
        </label>
        <p className="text-2xs text-muted">
          Its tab and chat are called this, ⌘K finds it by it, and it opens what it says aloud with it (&ldquo;{name.trim() || "Bob"} here, …&rdquo;). Tell the
          orchestrator &ldquo;ask {name.trim() || "Bob"} …&rdquo; and it is told who that is. Leave it empty for none.
        </p>
        <Button type="submit" variant="primary" disabled={setName.isPending}>
          Save name
        </Button>
      </form>
      {voiceOn && <VoicePick agent={agent} />}
    </div>
  );
}

/** The agent's own voice, with a Preview of it; "" is the instance's voice. */
function VoicePick({ agent }: { agent: string }) {
  const agents = useAgentVoices(true);
  const voices = useVoices(true);
  const settings = useVoiceSettings(true);
  const set = useSetAgentVoice();
  const toast = useToast();
  const [previewing, setPreviewing] = useState(false);
  const current = agents.data?.agents.find((entry) => entry.agent === agent)?.voice_id ?? "";
  const preview = () => {
    player.unlock(); // inside the click, before any await
    setPreviewing(true);
    endpoints
      .previewVoice({ voice_id: current || (agents.data?.default_voice ?? ""), speed: settings.data?.speed ?? 1, model: settings.data?.model ?? "" })
      .then(
        (result) => player.playNow({ textId: result.text_id, text: "Voice preview", rate: result.playback_rate }),
        (error: unknown) => toast.show({ tone: "danger", title: "Could not preview", description: error instanceof Error ? error.message : undefined }),
      )
      .finally(() => setPreviewing(false));
  };
  return (
    <section aria-label="Agent voice" className="flex flex-col gap-2 border-t border-border pt-3">
      <label className="flex flex-col gap-1 text-xs text-muted">
        Voice
        <select
          value={current}
          disabled={set.isPending || voices.isPending || agents.isPending}
          onChange={(event) =>
            set.mutate(
              { agent, voiceId: event.target.value },
              { onError: (error: Error) => toast.show({ tone: "danger", title: "Not saved", description: error.message }) },
            )
          }
          className={fieldClass}
        >
          <option value="">The instance&apos;s voice</option>
          {(voices.data ?? []).map((voice) => (
            <option key={voice.voice_id} value={voice.voice_id}>
              {voice.name}
            </option>
          ))}
        </select>
      </label>
      <Button compact icon={previewing ? Loader2 : Play} onClick={preview} disabled={previewing}>
        Preview
      </Button>
    </section>
  );
}
