// An HTML page (DESIGN.md 24.3). An agent wrote it, so it runs in a frame with an opaque origin:
// sandbox="allow-scripts" and nothing else (never allow-same-origin: with it the page would be
// crowsnest itself), no permissions, and a capability URL whose own policy says the same again and
// lets it load only its own files. It is never put into this document, not even as srcdoc, which
// would inherit this document's policy.
//
// The URL is asked for once per opening, outside the query cache: a refetch would give a new URL
// and so reload the page under its reader.
import { RotateCw } from "lucide-react";
import { useEffect, useState } from "react";
import { pagesApi } from "../../lib/pages-queries";
import { Banner } from "../ui/Banner";
import { Button } from "../ui/Button";
import { SkeletonRows } from "../ui/Skeleton";

type State = { kind: "opening" } | { kind: "open"; url: string } | { kind: "failed"; message: string };

export function SandboxedPage({ id, version, title }: { id: string; version: number; title: string }) {
  const [attempt, setAttempt] = useState(0);
  return <Frame key={`${id}/${version}/${attempt}`} id={id} version={version} title={title} onReload={() => setAttempt((n) => n + 1)} />;
}

function Frame({ id, version, title, onReload }: { id: string; version: number; title: string; onReload: () => void }) {
  const [state, setState] = useState<State>({ kind: "opening" });
  useEffect(() => {
    let cancelled = false;
    pagesApi.open(id, version).then(
      ({ url }) => {
        if (!cancelled) setState({ kind: "open", url });
      },
      (error: unknown) => {
        if (!cancelled) setState({ kind: "failed", message: error instanceof Error ? error.message : String(error) });
      },
    );
    return () => {
      cancelled = true;
    };
  }, [id, version]);

  if (state.kind === "opening") return <SkeletonRows rows={6} label="Opening the page" />;
  if (state.kind === "failed") {
    return (
      <div className="p-3">
        <Banner tone="danger">The page could not be opened: {state.message}</Banner>
        <Button className="mt-2" icon={RotateCw} onClick={onReload}>
          Try again
        </Button>
      </div>
    );
  }
  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="page-no-print flex items-center justify-between gap-2 border-b border-border px-3 text-2xs text-muted">
        <span>Runs in a sandbox: no network, no access to crowsnest.</span>
        <Button compact variant="ghost" icon={RotateCw} onClick={onReload}>
          Reload
        </Button>
      </div>
      {/* White behind it, as a browser shows a page that sets no background of its own. */}
      <iframe
        src={state.url}
        title={title}
        sandbox="allow-scripts"
        allow=""
        referrerPolicy="no-referrer"
        className="min-h-0 w-full flex-1 border-0"
        style={{ colorScheme: "light", backgroundColor: "Canvas" }}
      />
    </div>
  );
}
