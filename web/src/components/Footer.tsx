// Footer: copyright, version from /health ("DEV" for a development build), a link to a newer
// release when the server's update check found one (DESIGN.md 16.1).
import { useQuery } from "@tanstack/react-query";
import { endpoints, queryKeys } from "../lib/api";
import { formatVersion } from "../lib/format";

export function Footer({ className = "" }: { className?: string }) {
  const health = useQuery({ queryKey: queryKeys.health, queryFn: endpoints.health, staleTime: 60_000 });
  const version = formatVersion(health.data?.version);
  return (
    <footer className={`text-xs text-muted ${className}`}>
      <span>
        (C) 2026 Jeff Clement{version && `, ${version}`}
        {health.data?.update_available && health.data.latest_version && (
          <>
            {" ("}
            <a
              className="underline hover:text-heading"
              href={health.data.release_url}
              target="_blank"
              rel="noopener noreferrer"
              title="Release notes. The System page says how to update."
            >
              {health.data.latest_version} available
            </a>
            {")"}
          </>
        )}
      </span>
    </footer>
  );
}
