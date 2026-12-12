// Sandboxed workers (DESIGN.md 25): a project's Sandbox card as the API gives it.

/** The read-only sandbox detection: state, a sentence, and the command that fixes it. */
export interface SandboxStatus {
  state: "missing" | "unsupported" | "daemon_down" | "signed_out" | "no_policy" | "no_binary" | "ready";
  version?: string;
  detail: string;
  fix?: string;
}

export interface ProjectSandbox {
  enabled: boolean;
  hosts: string;
  cpus: number;
  memory: string;
  prepare: string;
  available: boolean;
  exists?: boolean;
  live?: number;
  runtime?: string;
  vm?: string;
  default_cpus: number;
  default_memory: string;
  status?: SandboxStatus;
}

export type ProjectSandboxInput = Pick<ProjectSandbox, "enabled" | "hosts" | "cpus" | "memory" | "prepare">;
