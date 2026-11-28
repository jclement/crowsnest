// PathText: a path as a person reads it (lib/format displayPath: relative to its root, ~ for home,
// cut in the middle), the whole path one tap away (R11 Fable B3/F8: three lines of temp path in a
// project's header). A tap toggles between the two; the title carries the whole for a mouse.
import { useState } from "react";
import { displayPath } from "../../lib/format";
import { cn } from "../../lib/cn";

export function PathText({ path, root, max, className }: { path: string; root?: string; max?: number; className?: string }) {
  const [whole, setWhole] = useState(false);
  const short = displayPath(path, root, max);
  if (short === path) return <span className={cn("font-mono", className)}>{path}</span>;
  return (
    <button
      type="button"
      onClick={() => setWhole((open) => !open)}
      title={path}
      aria-label={whole ? `${path} (show it short)` : `${short} (show the whole path)`}
      className={cn("inline min-h-0 text-left font-mono hover:underline", whole && "break-all", className)}
    >
      {whole ? path : short}
    </button>
  );
}
