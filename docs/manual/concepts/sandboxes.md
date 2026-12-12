# Sandboxed workers (experimental)

A project can run its workers in a **Docker Sandboxes** VM (`sbx`) instead of on the host. It is
off by default, and labelled experimental. Its purpose is narrow: **to protect the host** if an
agent goes wrong, such as installing software you do not want, reading your files or using your
SSH key. It does **not** keep the project's jobs, or its checks, apart from each other.

## What you need

Use an Apple silicon Mac or a Linux x86-64 or ARM64 host with KVM. Docker lists
[the local VM requirements and installation steps](https://docs.docker.com/ai/sandboxes/install).
Crowsnest checks for sbx 0.56.x on the server. On Linux the service account needs KVM access.
Linux uses the running server binary for guest hooks. Packaged Mac builds include the ARM64 Linux
helper. Developers can override it with `CROWSNEST_SANDBOX_BINARY`.

Open **System → Sandbox setup**. Run the indicated command on the host, then **Check again**.
After installing sbx, restart Crowsnest so it can find the new executable. A project requiring
a VM will refuse to create an eligible worker while sbx is missing. Your draft stays in the form.

Docker login and the worker's Claude login are separate. If Claude reports an authentication
error, open the job terminal, run `/login` inside the VM, then ask Claude to continue.
The VM stays with the project between jobs.

## Turning it on

Open a project's **Details** and go to the **Sandbox** card:

- **Run workers in a sandbox**: the switch.
- **Pre-approved hosts**: hosts the VM may reach without asking you, one per line (on top of
  sbx's own policy). Production hosts are never accepted.
- **Prepare script**: run once, when the project's VM is made (for example, install mise). The
  first agent can install tools too. Whatever is installed stays.
- **CPUs** and **Memory**: the VM's caps. The defaults are a third of the cores and 8 GB. Caps
  apply when the VM is made.

From then on, every new Claude worker of the project (a builder, or any role that gets a
worktree) is **sandboxed**: its card shows a `sandboxed` chip. Leads, reviewers, the orchestrator,
and Codex and Antigravity jobs stay on the host. On the new-job form, as a job of the project,
**Sandbox → Off for this job** runs one job on the host. Only you can choose that: a lead or an
agent asking for it is refused, and a sandboxed agent's child is sandboxed too, or waits for you.

**Rebuild VM** removes an idle VM. Land or discard its jobs first. Installed tools and VM
login state are lost. The next worker recreates the VM and runs the current prepare script.
The card reports failed setup and settings that will take effect on rebuild.

## Preview a web app

Start the app on `0.0.0.0` in the guest. On the job, choose **Preview port**, pair a computer
if needed, enter the guest port and select **Forward**. Crowsnest publishes a loopback port
on the host and forwards it to your computer. **Open** asks that computer to open its browser.
**Stop** removes the mapping. A preview belongs to the shared project VM.

## How a sandboxed job works

- **One VM per project.** All the project's sandboxed workers, and crowsnest's checks of their
  work, share one long-lived VM named `cn-<session>-p-<project>`. Tools and package caches stay
  between jobs.
- **Its own clone.** Each job works in its own clone of the repository inside the VM, on its job
  branch. The VM sees the repository's objects read-only, and never your main checkout's `.git`,
  your home folder or other repositories.
- **Commits come back.** When the agent stops, and before crowsnest accepts its done, crowsnest
  brings its commits back to the job's worktree on the host, from a bundle file. A bundle that
  carries any branch but the job's own is refused before anything is fetched. Uncommitted work
  stays in the VM, so the live diff shows only commits, and done is refused while the clone has
  uncommitted changes. The agent is told to commit early.
- **The check runs in the VM too**, never on the host, on a fresh copy of exactly the commit being
  accepted. crowsnest checks that the VM sees the copy unchanged before it runs anything. Because
  the VM is shared, one job's tests can leave something behind that a later check sees, as on the
  host. The evidence card says "It ran in the project's sandbox".
- **Land** merges the branch on the host with a merge commit, signed as your git signs. The
  worker's own commits are unsigned. Land then removes the job's clone and files from the VM. The
  VM itself stays for the project's other jobs. It goes when you turn the switch off and no
  sandboxed job of the project is still live.

## What the VM cannot do

- **No SSH agent, no Docker.** crowsnest makes the VM with `SSH_AUTH_SOCK`, `DOCKER_HOST` and
  `DOCKER_CONTEXT` removed, so it gets no SSH agent and cannot reach Colima. It cannot push or
  sign.
- **No production hosts.** Every protected host is denied in the VM's network policy, so the
  request gets a plain 403 and no card. crowsnest's guard runs inside as well and refuses a
  command that names one.
- **No crowsnest socket, no herdr.** The agent reaches crowsnest only through its own job socket
  in a mounted folder. crowsnest's main socket and herdr's are never mounted.

## Network cards

The VM can reach only hosts that sbx's policy or the project's list allows. When an agent hits
another host it gets a 403 at once, and you get a card: *Allow host:443 in the shared VM?*. **Allow in this project's sandbox** lets every sandboxed job of the project reach it
until the VM goes. **Always allow for this project** also adds it to the list (never offered for
an IP address or a private name). **Dismiss** says no. crowsnest answers sbx itself, on your word,
and tells the agent to retry. An agent can also ask before it is blocked, with the `allow_host`
tool. Its reason is shown in a box labelled as its own words.

## What is not there yet

- Codex, Antigravity, reviewers and leads are not sandboxed. iOS projects cannot be (the VM is
  Linux).
- Use text in briefs and answers. Files cannot be sent to a sandboxed worker. The other way round, a sandboxed agent cannot `publish` a page or attach files
  to its questions or results: crowsnest does not read files from the VM. The agent is told to
  put such things in its result or commit them.
- **Reviewers run on the host.** The review gate's reviewer is not sandboxed, and it may run the
  job's tests in the job's worktree on the host, which runs the worker's code there. Turn the
  review gate off for a sandboxed project if that matters to you.
- Removing a host from the project's list stops it being allowed in the next VM, not in the
  running one (sbx keeps the rule until the VM goes).
- Laptop SSH and 1Password stay outside the VM. Phone browsers cannot use laptop localhost links.
- "Ask an agent to rebase", fix jobs from review comments and "Update from base" are refused for a
  sandboxed job: its branch is made in the VM, so a change made on the host would be lost at its next
  commit. Send the agent a message instead.
- Your own `~/.claude` (skills, CLAUDE.md, claude.ai connectors) is not in the VM. crowsnest's
  instruction layers still reach the agent.
