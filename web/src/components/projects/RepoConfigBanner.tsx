// RepoConfigBanner: a project folder carries its own Codex (.codex/) or agy (.agents/)
// configuration that the human has not allowed as it is now. A Codex job would run its hooks with
// no review, outside Codex's sandbox (crowsnest hands Codex its own hooks with
// --dangerously-bypass-hook-trust, R9-S5); an agy job would run its .agents/ hooks, plugins and MCP
// servers with no review (crowsnest trusts the folder for agy's session, so agy's own trust
// question never comes; DESIGN 20.2). Jobs of that engine here do not start until the human has
// looked. The press sends the fingerprint this page showed; a change since is refused.
import { FolderLock } from "lucide-react";
import type { ProjectView } from "../../lib/projects";
import { useAllowAgyConfig, useAllowCodexConfig } from "../../lib/queries";
import { Banner } from "../ui/Banner";
import { Button } from "../ui/Button";
import { useToast } from "../ui/toast-context";

/** What each engine's banner says. */
const repoConfigWords = {
  codex: {
    name: "Codex",
    why: "This folder carries its own Codex configuration. A Codex job would run its hooks, and start any MCP servers it names, outside Codex's sandbox with no review, so Codex jobs here wait until you have read it.",
  },
  agy: {
    name: "agy",
    why: "This folder carries its own agy configuration. An agy job would run its hooks and plugins, and start any MCP servers they name, with no review (crowsnest trusts the folder for agy's session, so agy does not ask), so agy jobs here wait until you have read it.",
  },
} as const;

export function RepoConfigBanner({ project, engine }: { project: ProjectView; engine: "codex" | "agy" }) {
  const allowCodex = useAllowCodexConfig(project.slug);
  const allowAgy = useAllowAgyConfig(project.slug);
  const allow = engine === "codex" ? allowCodex : allowAgy;
  const toast = useToast();
  const words = repoConfigWords[engine];
  const config = engine === "codex" ? project.codex_config : project.agy_config;
  if (!config) return null;
  const files = config.files ?? [];
  const press = () =>
    allow.mutate(config.fingerprint, {
      onSuccess: () => toast.show({ tone: "success", title: `${words.name} jobs may start here`, description: files.join(", ") }),
      onError: (error) => toast.show({ tone: "danger", title: "Not allowed", description: error.message }),
    });
  return (
    <Banner
      tone="warning"
      icon={FolderLock}
      className="rounded"
      action={
        config.error ? undefined : (
          <Button compact variant="primary" disabled={allow.isPending} onClick={press}>
            Allow it for {words.name} jobs
          </Button>
        )
      }
    >
      <div className="flex flex-col gap-1">
        <span>{words.why}</span>
        <ul className="list-disc pl-4 text-2xs">
          {files.map((file) => (
            <li key={file} className="break-all font-mono">
              {file}
            </li>
          ))}
        </ul>
        {config.error && <span className="text-2xs text-danger">It cannot be read safely: {config.error}</span>}
      </div>
    </Banner>
  );
}
