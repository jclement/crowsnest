// The header's sign that a newer crowsnest exists (DESIGN.md 16.1): an icon on a phone, a chip
// from lg. It opens the update card on the System page, where it can also be hidden for that
// release.
import { Link } from "@tanstack/react-router";
import { CircleArrowUp } from "lucide-react";
import { noticeVersion, useHealth, useHiddenUpdate } from "../../lib/update";

export function UpdateNotice() {
  const health = useHealth();
  const version = noticeVersion(health.data, useHiddenUpdate());
  if (!version) return null;
  const label = `Update available: crowsnest ${version}`;
  return (
    <Link
      to="/system"
      hash="update"
      aria-label={label}
      title={label}
      className="inline-flex h-11 w-11 shrink-0 items-center justify-center gap-1 rounded text-xs text-chrome-fg hover:bg-chrome-hover md:h-7 md:w-7 lg:w-auto lg:border lg:border-chrome-border lg:px-2"
    >
      <CircleArrowUp className="h-4 w-4 shrink-0 text-chrome-warning" aria-hidden />
      <span className="hidden lg:inline">Update</span>
    </Link>
  );
}
