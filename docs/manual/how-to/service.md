# Start at login, and after a crash

`crowsnest service` runs crowsnest as a service of your own user: a LaunchAgent on macOS, a
systemd user unit on Linux. It needs no root. crowsnest then starts at login and comes back after
a crash or an update. herdr and every agent keep running while the service stops or restarts (on
Linux, logging out is different: see [Linux: lingering](#linux-lingering)).

## Install

1. If crowsnest is running in a terminal, stop it there with `Ctrl+C`. Its agents carry on.
   `install` refuses while another crowsnest serves the same session, or something else uses the
   port. It never stops what it finds.
2. Go to your home directory, in a terminal where `herdr`, `claude` and your other tools work. A
   project directory can put that project's own tool versions on `PATH`.
3. Look first, then install, with the flags you want it to start with:

```sh
crowsnest service install --bind tailnet --dry-run   # prints the file and changes nothing
crowsnest service install --bind tailnet
```

With no flags it starts as a bare `crowsnest` does. Before it writes anything, `install` prints
the exact command, the environment it copied, and where that `PATH` finds each tool. It also loads
the settings as the service will see them, and refuses if crowsnest could not start with them.
Then it starts the service and waits until it answers.

On a machine that has no login yet, the setup link is in the log: `crowsnest service logs`.

macOS may say that a background item was added. Leave it on in **System Settings → General →
Login Items**. A LaunchAgent runs only while you are logged in at the Mac's screen: after a
restart, it starts when you log in.

`crowsnest doctor` and the System page ([Open System](app:/system)) say whether the service is
installed, running, and starts at login. The System page's **Runs as a service** says whether this
crowsnest was started by it.

## What it copies from your shell

A service does not read your shell's profile, so `install` copies these variables, when they are
set, from the shell you run it in:

- `PATH`, without repeats and without entries that are not absolute
- the language and time zone (`LANG`, `LC_ALL`, `LC_CTYPE`, `TZ`)
- the XDG config, data and state directories, so it uses the same config file and database (on
  macOS `XDG_RUNTIME_DIR` too)
- where tools keep their files (`CLAUDE_CONFIG_DIR`, `CODEX_HOME`, `GNUPGHOME`, mise's directories)
- proxy and certificate settings
- `SSH_AUTH_SOCK`, only when the socket is in your home directory
- crowsnest's own options (`CROWSNEST_BIND` and so on) and `CROWSNEST_HEAVY_DEFER`

Add another by name with `--env DOCKER_HOST`.

The copy does not follow later changes. After you change `PATH` or move a tool, run `install`
again **with the same flags**: it replaces the whole file and restarts crowsnest.
`crowsnest service status` shows the command and the environment in use.

**Agents get their environment from herdr.** If the herdr session was already running when you
installed the service, its agents keep the environment herdr was started with. The service's copy
reaches them when crowsnest next starts herdr, for example after a reboot.

## Secrets are never copied

The service's file is plain text. A variable whose name looks like a key, token or password is
left out, even with `--env`, and so is a value with a password in its URL. `install` names each
one. The variables that turn the login off (`CROWSNEST_NO_AUTH`, `SUPPRESS_AUTH`) are left out
too. To run without a login on purpose, pass `--no-auth` to `install`.

Put crowsnest's own secrets in files only you can read (`chmod 600`), and name the files in
`~/.config/crowsnest/config.yaml`:

```yaml
username: jeff
password-file: ~/.config/crowsnest/password
elevenlabs-api-key-file: ~/.config/crowsnest/elevenlabs
notify-url-file: ~/.config/crowsnest/notify-url
```

A login chosen on the setup page is in the database, and needs none of this. For secrets that
agents use, rely on each tool's own sign-in or config file.

## Control it

| Command | Does |
|---|---|
| `crowsnest service status` | State, whether it starts at login, command, environment. Exit 1 when it is not running |
| `crowsnest service logs` | The last 100 lines; `-n 500` for more, `-f` to follow |
| `crowsnest service restart` | Restart it, for example after `brew upgrade crowsnest` |
| `crowsnest service stop` | Stop it until you start it or next log in |
| `crowsnest service start` | Start it again |
| `crowsnest service uninstall` | Stop it and remove its file. Your data, logs, herdr and agents stay |

On macOS the log is `~/.local/state/crowsnest/<session>/service.log`. Nothing trims it. On Linux
it is in the journal.

Each herdr session has its own service, so two can run side by side. Give the second its own
session, port and data directory, and add its `--session` to every command about it:

```sh
crowsnest service install --session work --port 2770 --data-dir ~/.local/share/crowsnest-work
crowsnest service status --session work
```

## Upgrades

The service starts crowsnest by a path that survives an upgrade: with Homebrew, the link in
Homebrew's `bin` directory. After `brew upgrade crowsnest`, or `crowsnest update` in a terminal,
run `crowsnest service restart`. An update installed through the web app's API restarts by itself.

## Linux: lingering

Without **lingering**, systemd ends your user services when your last login session ends. That
includes herdr and its agents when the service started herdr. crowsnest also does not start at
boot, only when you log in. `install`, `status` and `crowsnest doctor` say when lingering is off.
Turn it on with this command, which crowsnest never runs for you because it may ask for a
password:

```sh
loginctl enable-linger "$USER"
```

## What can go wrong

- **"a crowsnest that is not this service already serves…"**: stop the one you started by hand,
  then try again.
- **"did not answer"**: `crowsnest service logs` has the reason. The service keeps trying, at
  least 5 seconds apart on Linux and 10 on macOS. With `--bind tailnet` it fails until Tailscale is
  up, then starts by itself.
- **A tool is "not found"**: run `install` again, with the same flags, from a shell that finds it.
- **macOS over SSH**: launchd accepts the service only while you are logged in at the screen. The
  file stays in place and loads at your next login there.
- **"systemd's user manager did not answer"**: use a real login (SSH or a console), not `su` or
  `sudo`.

More: [Doctor checks](../troubleshooting/doctor.md) and [Back up, restore and
upgrade](backup-restore-upgrade.md).
