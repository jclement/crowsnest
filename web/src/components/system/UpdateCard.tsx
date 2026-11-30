// The update card on the System page (DESIGN.md 16.1): the version running, a newer one when there
// is one, and the one thing to do about it, which depends on how this crowsnest was installed
// (/health's update_method). Only a binary crowsnest may replace itself gets a button; the others
// get their command. After the button, the page waits for the server to come back as the new
// version and offers a reload, since the page itself is still the old version's.
//
// Nothing here needs the router: the System page's tests draw it without one.
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { CircleArrowUp, ExternalLink, LoaderCircle, RefreshCw } from "lucide-react";
import { useState } from "react";
import { ApiError, queryKeys, type Health } from "../../lib/api";
import { formatVersion } from "../../lib/format";
import { checkForUpdates, checkSummary, hideUpdate, noticeVersion, updateEndpoints, useHealth, useHiddenUpdate, waitForVersion } from "../../lib/update";
import { Banner } from "../ui/Banner";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { CommandLine } from "./CheckList";

/** Where an update started here has got to. */
type Progress =
  | { step: "idle" | "confirm" }
  | { step: "installing" | "restarting" | "done" | "lost"; version: string }
  | { step: "failed"; message: string };

/** No answer from crowsnest itself: the network, or a proxy's own error page (tailscale serve's). */
function lostResponse(error: unknown): boolean {
  return error instanceof ApiError && (error.status === 0 || error.code.startsWith("HTTP_5"));
}

export function UpdateCard() {
  const queryClient = useQueryClient();
  const health = useHealth();
  const [progress, setProgress] = useState<Progress>({ step: "idle" });
  const check = useMutation({ mutationFn: () => checkForUpdates(queryClient) });
  const data = health.data;
  // Plain --demo has no way to update, and nothing to say about it.
  if (!data?.update_method) return null;

  const install = async (target: string) => {
    setProgress({ step: "installing", version: target });
    let version = target;
    try {
      version = (await updateEndpoints.apply()).version;
    } catch (error) {
      // crowsnest's own answer is a refusal or a failure, and nothing changed. No answer may be
      // the restart beating the response: which version comes back settles it.
      if (!lostResponse(error)) {
        setProgress({ step: "failed", message: error instanceof Error ? error.message : String(error) });
        return;
      }
    }
    setProgress({ step: "restarting", version });
    const back = await waitForVersion(version);
    if (back) queryClient.setQueryData<Health>(queryKeys.health, back);
    setProgress({ step: back ? "done" : "lost", version });
  };

  const busy = progress.step === "installing" || progress.step === "restarting";
  const checks = data.update_method === "self" || data.update_method === "homebrew";
  return (
    <div id="update" className="scroll-mt-4">
      <Card
        title="Updates"
        aria-label="Updates"
        actions={
          checks && (
            <Button compact icon={RefreshCw} onClick={() => check.mutate()} disabled={check.isPending || busy}>
              {check.isPending ? "Checking…" : "Check now"}
            </Button>
          )
        }
      >
        <div className="flex flex-col gap-3 text-xs text-body">
          <Versions health={data} />
          {"version" in progress ? (
            <ProgressLine progress={progress} />
          ) : (
            <HowToUpdate
              health={data}
              confirming={progress.step === "confirm"}
              onAsk={() => setProgress({ step: "confirm" })}
              onCancel={() => setProgress({ step: "idle" })}
              onInstall={(version) => void install(version)}
            />
          )}
          {progress.step === "failed" && (
            <Banner tone="danger" role="alert">
              Not updated. {progress.message}
            </Banner>
          )}
          {!busy && check.isError && (
            <p role="alert" className="text-danger">
              {check.error.message}
            </p>
          )}
          {!busy && check.data && !check.isError && (
            <p role="status" className="text-muted">
              Checked at {new Date(check.data.checked_at).toLocaleTimeString()}. {checkSummary(data)}
            </p>
          )}
        </div>
      </Card>
    </div>
  );
}

function Versions({ health }: { health: Health }) {
  return (
    <dl className="grid grid-cols-[auto_minmax(0,1fr)] items-baseline gap-x-3 gap-y-1">
      <dt className="text-muted">Running</dt>
      <dd className="break-all font-mono">{formatVersion(health.version)}</dd>
      {health.update_available && health.latest_version && (
        <>
          <dt className="text-muted">Available</dt>
          <dd className="flex flex-wrap items-center gap-x-3">
            <span className="font-mono">{health.latest_version}</span>
            {health.release_url && (
              <a
                className="inline-flex min-h-11 items-center gap-1 text-accent hover:underline md:min-h-0"
                href={health.release_url}
                target="_blank"
                rel="noopener noreferrer"
              >
                Release notes <ExternalLink className="h-3 w-3" aria-hidden />
              </a>
            )}
          </dd>
        </>
      )}
    </dl>
  );
}

interface HowToUpdateProps {
  health: Health;
  confirming: boolean;
  onAsk: () => void;
  onCancel: () => void;
  onInstall: (version: string) => void;
}

/** The one action this installation has, or how it is updated instead. */
function HowToUpdate({ health, confirming, onAsk, onCancel, onInstall }: HowToUpdateProps) {
  const command = health.update_command && <CommandLine command={health.update_command} className="max-w-xl" />;
  if (health.update_method === "container") {
    return (
      <>
        <p>crowsnest runs in a container, so it does not check for releases. To update it, pull the new image and start the container again; keep its volume. With Docker Compose:</p>
        {command}
      </>
    );
  }
  if (health.update_method === "dev") {
    return (
      <>
        <p>This is a development build, so it does not check for releases. To update it, rebuild it in its checkout and start it again:</p>
        {command}
      </>
    );
  }
  const version = health.update_available ? health.latest_version : undefined;
  if (!version) return <p className="text-muted">No newer release is known. crowsnest looks once a day.</p>;
  if (health.update_method === "homebrew") {
    return (
      <>
        <p>Homebrew installed crowsnest, so Homebrew updates it. Run this on its machine, then restart crowsnest. Running agents keep running in herdr.</p>
        {command}
        <HideNotice health={health} />
      </>
    );
  }
  if (!confirming) {
    return (
      <div className="flex flex-wrap items-center gap-2">
        <Button variant="primary" icon={CircleArrowUp} onClick={onAsk}>
          Update and restart…
        </Button>
        <HideNotice health={health} />
      </div>
    );
  }
  return (
    <div role="group" aria-label="Confirm the update" className="flex flex-col gap-2 rounded border border-border bg-surface-sunken p-3">
      <p>
        Install crowsnest <span className="font-mono">{version}</span> and restart? Running agents keep running in herdr. This page loses its connection for a few
        seconds and reconnects by itself.
      </p>
      <div className="flex flex-wrap gap-2">
        <Button variant="primary" autoFocus onClick={() => onInstall(version)}>
          Update and restart
        </Button>
        <Button variant="ghost" onClick={onCancel}>
          Cancel
        </Button>
      </div>
    </div>
  );
}

/** Hides or shows the header's notice for this release, in this browser. */
function HideNotice({ health }: { health: Health }) {
  const shown = noticeVersion(health, useHiddenUpdate()) !== null;
  return (
    <Button variant="ghost" className="self-start" onClick={() => hideUpdate(shown ? (health.latest_version ?? null) : null)}>
      {shown ? `Hide the header notice for ${health.latest_version}` : "Show the header notice again"}
    </Button>
  );
}

function ProgressLine({ progress }: { progress: Extract<Progress, { version: string }> }) {
  const version = <span className="font-mono">{progress.version}</span>;
  switch (progress.step) {
    case "installing":
    case "restarting":
      return (
        <p role="status" className="flex items-center gap-2">
          <LoaderCircle className="h-4 w-4 shrink-0 animate-spin text-accent" aria-hidden />
          <span>
            {progress.step === "installing" ? <>Downloading and verifying {version}…</> : <>Restarting. Waiting for {version} to answer…</>}
          </span>
        </p>
      );
    case "done":
      return (
        <Banner
          tone="success"
          action={
            <Button compact onClick={() => window.location.reload()}>
              Reload the page
            </Button>
          }
        >
          Now running {version}. Reload to get its web app too.
        </Banner>
      );
    case "lost":
      return (
        <Banner tone="warning" role="alert">
          crowsnest has not come back as {version}. If it has stopped, start it again on its machine; its log says what happened. Your agents are still running in
          herdr.
        </Banner>
      );
  }
}
