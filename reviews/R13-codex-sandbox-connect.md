# Crowsnest usability review — Sandboxes and Connect

Static review of Crowsnest `bd95a85c` and local devtun `c37800c`. I traced the form, job creation, launch, VM lifecycle, herdr environment and packaging, and looked at the tracked phone screenshots for layout context. The scenarios below come from source inspection. I did not launch a VM, exercise a real connection or run the test suite.

**Make two things visible wherever work starts. Where will this run? Which computer is connected?** Today I can see my project, engine and destination and still be wrong about both. Fix execution placement first. Then add Connect, starting with one working preview from a job on the computer in front of me.

## Findings in priority order

### 1. High — An enabled project can run new workers on the host after a restart

Turn on sandboxing, then start Crowsnest with a service PATH that lacks sbx. [Startup](../cmd/crowsnest/sandbox_wiring.go#L60) creates no sandbox configuration. [Job selection](../internal/jobs/sandbox.go#L46) then treats even an enabled project as unsandboxed. The [delegation check](../internal/jobs/delegate.go#L170) relies on that same answer. A failed settings read also looks like an off switch. By contrast, a job already marked sandboxed encounters a readiness check and stops if unavailable.

This is documented behavior and [covered by a test](../internal/jobs/sandbox_test.go#L63). Changing it is a product decision. I recommend that a saved requirement survive a missing dependency. Keep the brief, hold eligible workers, show the missing prerequisite, and offer **Retry** or a human-only **Run once on quark**. Leave projects that never enabled sbx alone. Treat a settings read failure as unknown and retry. Apply the same decision everywhere jobs originate.

### 2. High — “Off for this job” can stick for the next job

In the [phone sheet](../web/src/components/jobs/NewJobButton.tsx), choose a sandboxed project, send to a job, select Off, submit, then enter another brief without closing the sheet. [NewJobForm](../web/src/components/jobs/NewJobForm.tsx#L94) resets the override on a project change. [Success](../web/src/components/jobs/NewJobForm.tsx#L178) clears text and attachments but leaves the override. Collapse Options and the summary omits it completely.

Clear the exception after a successful submission. Keep it on a retry of that same request. Reset it when changing destination or engine. Add a two-submit test that inspects the second POST. Keep the resolved destination visible even with Options closed.

### 3. High — The form describes the project default even when it cannot apply

The [selector](../web/src/components/jobs/NewJobForm.tsx#L394) checks enabled and available. The [server](../internal/jobs/sandbox.go#L41) also checks the engine, worktree isolation, directory, role and job type. The form initially targets the lead, which runs on the host. A human can select Codex or Antigravity and still see “The project's setting”. Codex has its own restrictions, distinct from the project's Docker VM. A host reviewer may also run tests from the worker's branch.

Have the server resolve placement from the same inputs it uses at creation. Show one line above **Give job**, repeat it on the receipt and job detail, and check it again on submit. If the proposed VM becomes a host execution, stop for a fresh choice. A stale form must never silently authorize that change.

| Example selection | Always-visible line |
| --- | --- |
| Project lead | **Lead on quark** · Delegated workers follow project settings |
| Eligible worker | **Project VM · Linux** · Checks here · Reviewer on quark |
| Codex | **quark · Codex sandbox** · Outside the project VM |
| One-job exception | **quark · Outside VM for this job** · Undo |
| Missing dependency | **VM unavailable** · sbx missing on quark · Fix setup |

Use the configured instance name. “Your Mac” becomes actively confusing when a MacBook is connected to a different Mac.

### 4. High — The release leaves setup unfinished and a fix can appear ineffective

The [release](../.goreleaser.yml#L18) builds four Crowsnest targets but the Mac archive lacks the [Linux helper](../cmd/crowsnest/sandbox_wiring.go#L87). The user has to find a source tree and build it. The [probe](../internal/sandbox/probe.go#L88) accepts Apple silicon hosts and sbx 0.56.x. A Linux Crowsnest instance remains unsupported even with a Mac client. Missing startup wiring can show Homebrew advice on an unsupported host. Installing sbx after startup won't recreate the wiring. A cached signed-out or uninitialized-policy result can last a day after repair.

Ship the matching helper with the supported Mac install, including updates. Show a single **System → Sandboxes** checklist with the host, supported versions, daemon, login, policy and helper. **Check again** should refresh failed checks, including diagnosis, and explicitly explain when a service restart is required. Show a compact status link near **New job** in [ProjectDetail](../web/src/components/projects/ProjectDetail.tsx#L124). Keep caps, host list and setup script under Details.

### 5. Medium — “Saved” doesn't tell me what the running VM is doing

[ProjectSandboxChanged](../internal/jobs/sandbox_teardown.go#L121) can return after persisting settings without updating the VM. [Allow failures](../internal/jobs/sandbox_launch.go#L549) with an empty job ID go unreported. Removed hosts remain allowed until recreation. Caps and bootstrap edits wait for the next VM. [Failed bootstrap](../internal/jobs/sandbox_launch.go#L511) is journaled and the job starts anyway. The [card](../web/src/components/projects/SandboxCard.tsx#L23) also renders an editable empty form after a failed initial fetch.

Distinguish **Saved**, **Applied**, **Pending rebuild** and **Setup failed**. Never offer Save against unread settings. Show the last setup result, active jobs and a rebuild action that waits for an idle VM and states what installed tools will be lost. A failed setup needs a visible recovery action. Avoid automatic reruns of arbitrary setup scripts.

### 6. Medium — Shared networking can name the wrong job

[Network polling](../internal/jobs/sandbox_network.go#L106) chooses the most recently active job in a shared VM. If A requested a host while B just printed output, the card can name B and the retry message can go to B. Use **Project shop wants registry.npmjs.org** for VM-level events. Show the scope and active jobs, and reserve job attribution for explicit, attributable `allow_host` requests. Keep these decisions in Crowsnest.

### 7. Medium — The brief accepts files the worker cannot see

[Creation](../internal/jobs/protocol.go#L87) accepts attachments and the [brief writer](../internal/jobs/briefs.go#L75) copies the brief text into the guest. The [manual](../docs/manual/concepts/sandboxes.md) explains that the files stay on the host. Catch this at attach, paste, drop and destination change, including replies. Preserve the draft and offer to paste text. In the diff, show **Last synced commit** and explain why an active worker can still have an empty diff.

## Connect as it should feel

Use a laptop icon beside the instance name in the [desktop header](../web/src/components/AppFrame.tsx#L193). On a narrow phone, make the existing instance name open the sheet and provide a labeled menu and palette action. Keep the heartbeat for browser connectivity and Machines for other Crowsnest servers. I can have a healthy browser, a disconnected laptop, and a healthy VM simultaneously.

1. **Connect computer** opens a sheet for quark. It shows **No computer connected**, a copy button for one curl command, the supported platforms and what will run. No package manager, shell profile edits or separate SSH setup.
2. Paste on the laptop. The launcher obtains the matching client from this instance and starts it in the foreground. Confirm the matching device in the signed-in sheet. A failed download, abandoned prompt or incompatible version leaves the current device alone.
3. The header now reads **MacBook · 1 port**. Opening it shows the actual port mappings, whether desktop prompts work, the status of each optional service, **Switch computer** and **Disconnect**. The terminal shows the same outcome and how to quit.
4. A worker starts Vite. Its job shows **Preview on MacBook** with the actual local URL. If 5173 was occupied and the local port is 5181, use 5181 everywhere. On a phone, **Open on MacBook** must send the action to that computer. A localhost link on the phone goes to the phone.
5. Connect from the desktop. The sheet says **Replace MacBook with Studio?** Once confirmed, the old client exits with “Replaced by Studio”. Work, herdr panes and VMs keep running.

### How I would build it

**One client per instance.** Use an outbound connection from the laptop over the existing HTTPS origin. A versioned WebSocket is a reasonable first transport. Keep control traffic responsive during large previews. Use a separate, short-lived pairing flow with browser confirmation. Keep login credentials out of the copied command and shell history. Offer a verified manual install for people who prefer to inspect downloads. Use the configured reachable origin and flag localhost-only setups before offering a command for another computer.

**Separate pairing from resuming.** Give each confirmed pairing a new generation. Only the current generation can resume. Swap ownership atomically, cancel the old streams and outstanding prompts, discard grants and reject late replies. A connected former client quits immediately. A sleeping one cannot be made to exit until it wakes. On waking it must exit on replacement, even if the new machine has since disconnected. An ordinary Wi-Fi interruption can resume the same generation. Never let automatic reconnect turn into automatic takeover.

**Build small clients separately.** Build a dedicated Go command for darwin/linux × amd64/arm64 with `CGO_ENABLED=0`. Exclude the web app, database, agent engines and sbx helper. Produce the four artifacts before packaging the server, include them in the installation and image, and serve the matching version. Test archives, Homebrew, self-update and container installs together. Measure sizes before deciding between compressed embedded assets and a versioned sibling directory. The Linux VM helper and the laptop client have different jobs.

**Use stable paths.** Give each instance a private shim directory and stable local endpoints. Prepend the directory for a new dedicated herdr server through [SessionOptions.Environ](../cmd/crowsnest/serve.go#L511). Also use the same builder in [orchestrator and lead panes](../internal/orch/start.go#L154) and [worker panes](../internal/jobs/launch.go#L435), which reconstruct PATH. If introducing `CROWSNEST_CONNECT_SOCKET`, allow that one non-secret locator through [ScrubEnv](../internal/herdr/session.go#L60). Keep the existing agent API separate. A locator is not authorization.

[EnsureSession](../internal/herdr/session.go#L126) reuses a running server. Existing shells cannot inherit a later environment change. Offer a one-time shell setup line for old panes and check actual resolution in login shells, including the [container profile](../deploy/profile.sh). Once installed, switching computers changes who answers at the stable endpoints. Never restart herdr to switch laptops. Server-side Git during Land runs outside herdr and needs a separate explicit decision about which signing service to use.

**Keep the VM boundary.** Leave host shims, laptop services and agent sockets out of sbx. Preserve [sbx environment filtering](../internal/sandbox/sbx.go#L41). Offer host previews first, then an explicit VM preview path. A listener in the guest needs a separate VM-to-host publishing step before laptop forwarding can reach it. Show each step in the job when it fails. Limit the first release to chosen development ports on local loopback. Label shared VM ports by project unless the job is known.

**Keep approval local.** devtun already builds without cgo and invokes optional desktop helpers. See its `.goreleaser.yml` and `internal/prompt/dialog_{darwin,unix}.go`. Use prettyprompt when installed, osascript on macOS, zenity, kdialog or yad on Linux, then the foreground terminal. No available prompt means decline. The browser can say **Waiting on Studio**. Laptop approvals belong on Studio. Crowsnest continues to handle job approvals and sbx network requests.

**Make the disconnected policy explicit.** Here “local” means the Crowsnest host. Preserve existing host tools when Connect is disabled. In Connect mode, offer host fallback as an explicit preference. Resolve the real host tool outside the shim directory and avoid chaining back into a devtun shim.

| State at invocation | Recommended op behavior |
| --- | --- |
| Client ready | Request laptop approval for supported operations |
| No client and host fallback explicitly enabled | Use the real host op if available |
| No client and no fallback | Explain how to connect on stderr and return failure |
| Reconnecting, denied, timed out, unsupported, or disconnected mid-call | Fail that call. Never retry against a different account or computer |

Start with previews and URL opening. Add 1Password and SSH as separately enabled services after the handoff behavior is proven. Keep existing host SSH behavior intact unless the user opts in. A laptop approval does not prevent a value returned to a host process from being visible there. Avoid promising isolation between processes running as the same host user.

**Reuse devtun selectively.** Its `internal/session` owns SSH lifecycle, `internal/shim` owns CLI behavior, and `internal/prompt` owns dialogs. Those Go internal packages cannot be imported directly by Crowsnest. Extract small shared packages where their behavior should stay identical. Preserve devtun's distinction between operations on host files/processes and decisions made on the laptop. Crowsnest already [recognizes devtun's opener](../internal/opener/opener.go#L63). Test coexistence and make one provider active at a time.

## Release sequence and proof

1. **Placement and recovery.** Test two consecutive phone submissions, default lead, engine changes, missing sbx on restart, failed settings reads, delegation, stale diagnosis after login, failed bootstrap and two concurrent jobs. Add demo fixtures for ready and broken states because normal demo mode disables sbx.
2. **Connect and preview.** From a clean install, connect A, open a preview with a port collision, sleep A, pair B, wake A and verify B remains active. Repeat with an existing herdr session and a server restart. Confirm the same job continues.
3. **VM previews.** Demonstrate one real sbx app from VM through host to laptop, then stop it and verify the mapping disappears. Show useful errors at each hop.
4. **Optional laptop services.** Test desktop and headless prompts, missing tools, explicit denial, offline fallback, a switch during a pending prompt, and the absence of laptop access inside sbx.

The first end-to-end demo I would want is a sandboxed worker building a web app, a preview opening on the connected laptop, and that preview moving to a second computer without restarting the worker.
