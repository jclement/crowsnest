// Settings → Voice's ElevenLabs key (DESIGN.md 13.6): paste a key, the server tests it against
// ElevenLabs and keeps it, and talk mode is on at once; Replace and Remove work the same way. The
// key is write-only: the field is cleared after every attempt and the server never sends it back.
// A key given by the server's configuration wins, and is shown read-only with where it came from.
import { KeyRound, Loader2, Trash2 } from "lucide-react";
import { useState, type FormEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { endpoints, queryKeys, type VoiceKeyStatus } from "../../lib/api";
import { Banner } from "../ui/Banner";
import { Button } from "../ui/Button";
import { SkeletonRows } from "../ui/Skeleton";
import { useToast } from "../ui/toast-context";

export const voiceKeyQuery = ["voice", "key"] as const;

const inputClass =
  "min-h-11 w-full rounded border border-border-strong bg-surface px-2 font-mono text-sm text-heading placeholder:text-muted focus-visible:outline-2 focus-visible:outline-accent md:min-h-8";

/** The key's status and, where the app may change it, the form. */
export function VoiceKeySection() {
  const status = useQuery({ queryKey: voiceKeyQuery, queryFn: endpoints.voiceKey });
  if (status.isPending) return <SkeletonRows rows={2} label="Loading the ElevenLabs key" />;
  if (status.isError) {
    return (
      <Banner tone="danger" className="rounded">
        Could not read the ElevenLabs key's status: {status.error.message}
      </Banner>
    );
  }
  return <VoiceKeyBody status={status.data} />;
}

export function VoiceKeyBody({ status }: { status: VoiceKeyStatus }) {
  return (
    <section aria-label="ElevenLabs key" className="flex flex-col gap-2 text-xs text-body">
      <h3 className="flex items-center gap-1.5 text-sm font-medium text-heading">
        <KeyRound className="h-3.5 w-3.5" aria-hidden /> ElevenLabs key
      </h3>
      <p data-testid="voice-key-state">{describe(status)}</p>
      {status.editable ? (
        <KeyForm status={status} />
      ) : status.locked ? (
        <p className="text-muted">{status.locked}</p>
      ) : null}
    </section>
  );
}

function describe(status: VoiceKeyStatus): string {
  if (!status.set) return "Talk mode is off: no key. Paste an ElevenLabs API key to turn it on; no restart needed.";
  if (status.source === "settings") return "Talk mode is on, with the key set here.";
  return `Talk mode is on, with the key the server's configuration gives (${status.source}). It wins over a key set here: change or remove it there.`;
}

function KeyForm({ status }: { status: VoiceKeyStatus }) {
  const [key, setKey] = useState("");
  const [error, setError] = useState("");
  const client = useQueryClient();
  const toast = useToast();
  const changed = (next: VoiceKeyStatus) => {
    client.setQueryData(voiceKeyQuery, next);
    void client.invalidateQueries({ queryKey: queryKeys.me });
    void client.invalidateQueries({ queryKey: ["voice"], predicate: (query) => query.queryKey[1] !== "key" });
  };
  const save = useMutation({
    mutationFn: (value: string) => endpoints.setVoiceKey(value),
    onSuccess: (next) => {
      changed(next);
      setError("");
      toast.show({ tone: "success", title: "Key saved", description: "ElevenLabs accepted it. Talk mode is on." });
    },
    onError: (caught: Error) => setError(caught.message),
    // Write-only: the field never keeps the key, whether it was taken or not.
    onSettled: () => setKey(""),
  });
  const remove = useMutation({
    mutationFn: () => endpoints.removeVoiceKey(),
    onSuccess: (next) => {
      changed(next);
      setError("");
      toast.show({ tone: "success", title: "Key removed", description: "Talk mode is off." });
    },
    onError: (caught: Error) => setError(caught.message),
  });
  const busy = save.isPending || remove.isPending;
  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (key.trim()) save.mutate(key.trim());
  };
  return (
    <form onSubmit={submit} className="flex flex-col gap-2">
      <label className="flex flex-col gap-1 text-2xs font-medium text-muted">
        {status.set ? "Replace the key" : "API key"}
        <input
          type="password"
          name="elevenlabs-api-key"
          autoComplete="off"
          spellCheck={false}
          autoCapitalize="none"
          placeholder="sk_…"
          value={key}
          onChange={(event) => setKey(event.target.value)}
          className={inputClass}
        />
      </label>
      {error && (
        <Banner tone="danger" role="alert" className="rounded">
          {error}
        </Banner>
      )}
      <div className="flex flex-wrap gap-2">
        <Button type="submit" variant="primary" compact disabled={busy || !key.trim()}>
          {save.isPending ? <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden /> : null}
          {save.isPending ? "Testing with ElevenLabs…" : status.set ? "Test and replace" : "Test and save"}
        </Button>
        {status.set && (
          <Button type="button" variant="danger" compact disabled={busy} onClick={() => remove.mutate()}>
            <Trash2 className="h-3.5 w-3.5" aria-hidden /> Remove
          </Button>
        )}
      </div>
      <p className="text-2xs text-muted">
        The key is tested with ElevenLabs before it is kept, and never shown again. The server keeps it in a file only its own user can read
        {status.file ? (
          <>
            {" "}
            (<span className="font-mono">{status.file}</span>)
          </>
        ) : null}
        ; agents run as that same user, so they could read it too. Backups do not include it.
      </p>
    </form>
  );
}
