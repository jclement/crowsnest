# R12 usability review, by using it (Fable)

Round 3 of 3, the last before `v0.2.0`. Reviewed `main` at `448d17d` on 2026-11-28, in demo mode
(`serve --no-auth --demo`, port 28310), driven with Playwright. This file is the only thing I wrote
to the repository.

**How I looked.** Phone 390x844 with touch in WebKit and Chromium; desktop 1440x900 in Chromium;
light and dark; all five themes (Crowsnest, Phosphor, Deep sea, Ember, High contrast) on a phone and
a desktop, six views each, with a measured contrast pass. Taps are counted from my scripts; times
are automation timings, so lower bounds. Screenshots are named in backticks and live in
`/private/tmp/claude-501/-Users-jsc-Work-crowsnest/6d080095-4421-4734-8e24-e7da3e9b2a0e/scratchpad/shots/`
(340 files; scripts in `../scripts/`, their output in `../logs/`).

**Two things about my setup.**
- The binary was rebuilt under me at 20:46 by another session (`v0.1.0-545-g448d17d-dirty`; the
  tree was dirty only with regenerated screenshots and two untracked review files, no source). The
  first half of this review ran on the 20:25 build, the second half on the 20:46 one. Same commit.
- Voice: I pointed the demo at the test suite's own fake ElevenLabs
  (`web/e2e/support/fake-elevenlabs.mjs`, loopback port 28311, never the real service) and used
  Chromium's fake microphone. That is one more local process than the brief named. It is the first
  time in three rounds that hold-to-talk was exercised.

**Sizes:** minutes, hours, a day.

## Verdict

Ship it after three small fixes. Round 2's work is real: of the 23 Broken and before-the-tag items
from the two round-2 reviews in the table below, 18 are fixed, 1 is mostly fixed, 3 are fixed badly
and 1 made something worse. Nothing is
broken in a way that loses work or misleads about state. Counts agree everywhere I compared them,
the frame no longer scrolls away, offline is handled honestly, 40 jobs with hostile titles lay out
cleanly, and every theme passes a measured contrast check except code comments in two dark themes.

The three things I would not tag without are all "a good moment that was built and then does not
show": Land ends on the wrong tab with nothing said, snooze's Undo toast usually never appears,
and the first-run hint on a phone has a hole in its paragraph. Each is minutes.

## 1. Round 2, checked by using it

F = R11 Fable, O = R11 Opus.

| Item | Verdict | Evidence |
|---|---|---|
| O N-B1: the app frame scrolls away on a phone | **Fixed** | Seven views, both engines, scrolled to the end and swiped three more times (a real touch gesture in Chromium): `scrollY` 0, document 844 px every time (`logs/s17.log`) |
| O N-B2: a sent-back job still "Ready to land" | **Fixed**, one new wrinkle | Sent a line comment on done job j_25: header "Changes requested", no queue row, gone from "to land". The fix job it starts is filed under Unfiled with a raw title (S1 below) |
| O N-B3 / F B1: "running" means three things | **Fixed** | API: 9 running, 1 queued, 16 need you. Chips: "All: 16 need you · 9 running · 1 queued"; Unfiled row and Projects footer agree. With 40 extra jobs: "17 running · 24 queued" on Mobile, "31 of 32 slots in use · 25 waiting for a slot" |
| O N-B4: offline give says "Giving…" for ever, then makes two | **Fixed** | Offline: "Not given: This browser is offline. Your text is kept…" with Retry in under a second; back online, Retry made exactly one job (`nb4-webkit-offline-800`) |
| O N-B5: a missing job is a skeleton for 5 to 10 s | **Fixed** | "There is no job j_999." in 70 ms |
| O N-B6: an answered item names the wrong project | **Fixed** | "Approval · Website · j_14 … Already denied." (`nb6-webkit-answered`) |
| O N-B7: the picker raises the keyboard | **Fixed** | Focus is on a `DIV` when the picker opens on a phone |
| F B2: Limits card stale after a save | **Fixed** | Saved 5: card reads "14 of 5 slots in use … Limit 5 at once" at once; Reset puts 32 back |
| F B3: protocol text in Chat and the decision screen | **Fixed** | Chat: a "your answer" chip, "Friday", "to “Ship v0.2 on Friday?”" (`chat-cr-talk-after`). No bracket text or "VERDICT:" anywhere I looked |
| F F1 / O F-new 3: "+" cannot choose a project | **Fixed** | "For" is first in the sheet and came back as Website on the next open (`j2-wk-plus-open`, `j2-wk-plus-given`) |
| F F2: "Ready to land" opens on Overview | **Made something worse** | It opens on Review now. But the tab is recomputed when the job's state changes, so pressing "Yes, merge" throws you to Overview and hides the new Landed card (M1 below) |
| F F4: snooze is silent, no undo | **Fixed badly** | "N snoozed" is a link and "Bring back" works. The toast with Undo did not appear in Chromium on a phone (3 of 3 tries) or a desktop (1 of 1), and appeared in WebKit once in two tries (M2 below). The builder's own `web/screenshots/r11/after-snooze-after-phone-chromium.jpg` shows no toast either |
| F F3: a multi-select spends 600 px on its footer | **Fixed** | One list of checkboxes, "Submit 2 chosen": 3 taps, 1.3 s (`j3-wk-decide-question_q_2`, `f3-webkit-multi-ticked`) |
| F F6 / O F-new 6: palette ranking and verbs | **Fixed** | "nudge", "cancel j_22", "snooze", "do not disturb", "tailnet", "theme" all lead with the right row; Give job never leads for one or two words (`logs/s16.log`). Leftover: for one word the manual ranks under Send and Give ("accepted" finds the page 5th) |
| F F8, F9 / O F-new 2: absolute paths, pane names | **Fixed** | "in …/demo-src/crowsnest", "worker j_12", "Message to j_6". Pane names only on Agents |
| O F-new 1: one approval card, one vocabulary | **Fixed** | The Now row, the tray and the decision screen show the same title, label and body (`desk-now-row-open`, `j3-wk-approval-open`) |
| F F5: a failed job is a dead end | **Fixed** | "Give it again" opens the form with the brief filled; "Dismiss" takes it out of Needs you with a toast |
| F F7: two taps per folder | **Fixed** | One tap goes in; a project created in 6 taps (`j7-webkit-picker-alpha`) |
| F Delight 2 / O: the Land beat | **Fixed badly** | The Landed card is good ("Merged into main … 1 file +11 −0 · $3.21 · 2h 10m from brief", `j5-chromium-j25-merged-3200`) but you only see it if you picked the Review tab by hand (M1) |
| F Delight 5: a reply that lands | **Fixed badly** | "Sent: the agent has it · “…”" shows after messaging a running job (WebKit). After replying to the *stuck* job, the case it was asked for, nothing showed in Chromium in 2 of 2 tries (`j4-cr-stuck-sent-400`). Not tried on the stuck job in WebKit |
| O F-new 5: queued cards say what they wait for | **Fixed** | "Waits for the orchestrator: it takes the job when it is free" (`load-chromium-phone-jobs-long`) |
| O F-new 13 / F F15: keyboard | **Mostly fixed** | `j`/`k` walk Now's rows, Enter opens one, Esc closes the Inbox's item, key caps show on desktop choices. Esc does not close an opened Now row |
| O F-new 7: comment composer below the fold at 1440 | **Fixed** | Save comment at y=863 of 900, with "Ctrl or ⌘ Enter saves" |

Not re-tested: the refused-Land card (O-B7); focus after answering from a Now row; anything on a
real phone.

## 2. The ten journeys, timed against rounds 1 and 2 (phone unless noted)

| Journey | Round 1 | Round 2 | Now |
|---|---|---|---|
| 1. Land on Now cold | Give a job 2.7 screens down | Content in 100 to 175 ms; projects at y=539 | Content in 111 to 135 ms. Above the fold: the count sentence, the hint (it says "demo" now), three rows, "Review all 16", the first project. The hint's paragraph has a gap in it (M3) |
| 2. Give a job | 2 swipes + 2 taps; no project from the palette | "+": 3 taps, no project | "+": 4 taps with a project (2 of them the native picker), 1.4 s; the choice is remembered. Palette `@mobile …`: 2.0 s. Voice (fake service): hold, speak, let go, "Heard (edit if it is wrong)" with project chips, Create: about 5 s, 2 taps |
| 3. Answer | Question 2 or 3 taps; dangerous 3 | Question 2; approval 2; dangerous 3 | Same counts. Dangerous from a Now row: 3 taps, 0.6 s. A question from the tray on Jobs: 3 taps, 1.5 s. Inbox → decision: 46 ms. Double tap answers one item (`j3-wk-doubletap-450`) |
| 4. Stuck agent | The agent's words 1.5 screens down | 1 tap; Reply first | 2 taps (Review all, the row), 1.6 s: with 7 blocking items the stuck job is 5th and Now shows three. Reply, type, Send: 2.4 s in all. No "Sent" line afterwards (M2) |
| 5. Review and land | First code line y=1098; 20 taps for 10 files; merge 4 taps and a scroll | y=562; line comment 2 taps to the composer; Land 4 taps | y=562 (desktop 522). Viewed advances. Line comment: 4 taps, 1.9 s. Send 3 comments: 2 taps. Land from Now: 4 taps, 2.8 s, no scroll; ends on Overview with no Landed card (M1) |
| 6. Five projects | Counts only | Counts, running and queued apart | Same. Still no "today" per project (Later) |
| 7. New project | Worktrees offered | Two taps per level | 6 taps, 5.0 s. One tap per level; the folder's facts ("git repo on GitHub, branch main, has a check task") are shown before you choose |
| 8. Settings | Links broke the header | More → Settings; Limits card stale | More → Settings: 2 taps, 1.6 s. Theme: 0.9 s. A limit saves and the card follows. Tailnet: Section picker, 2 more taps. The page is 13,139 px; the picker makes that fine |
| 9. "Accepted" | "?" beside the check | Same | "?" beside the chip: 1 tap, 0.7 s, the right section with "Read the whole page" |
| 10. Palette | No routing | Ranking wrong | Right for every query I tried but the two leftovers above |

Also tried:
- **40 jobs at once**, with a 170-character title, a 140-character unbroken word and a CJK-and-emoji
  title: nothing overflowed at 390 or 1440; lists appeared in 55 to 160 ms
  (`load-chromium-phone-jobs-long`).
- **Queue zero** (everything snoozed): "Nothing needs you. 12 snoozed." and "29 jobs still running;
  this fills when one needs you." It is the calmest screen in the product (`zero-chromium-now`).
- **Offline answer**: "Sending “Apply it”…", then it went through by itself on reconnect.
- **Themes**: 120 screenshots in 20 contact sheets (`sheet-phone-dark-now`,
  `sheet-phone-light-decide`, `sheet-phone-dark-review`). No clipping or wrapping damage in any.
  Measured contrast below 4.5:1 only for code comments on added and removed diff lines, in Deep sea
  dark (3.6 to 3.9) and Ember dark (3.8 to 4.1).

## 3. MUST fix before the tag

Three, all minutes, all low risk.

**M1. Land ends on the wrong tab, and nothing says it merged. (Broken; every size; minutes)**
- *Where:* a "Ready to land" job opened from the queue (Now, Inbox, tray, palette, board card):
  the common door.
- *Saw:* Merge, "Yes, merge", and within 600 ms the sheet is on **Overview**: Result, the check,
  the Brief. The only sign is a small "Merged" chip. The Landed card, with the merge commit, the
  size, the spend and "Next to land →", is on the Review tab, which you have just been taken off.
  There is no toast (round 2 removed it in favour of the card). `j5-webkit-j18-merged-600`
  (phone), `land-desk-after` (desktop: tab=Overview, Landed card count 0 at 0.3, 1.2 and 3 s).
  When I tapped Review myself first, it stayed and the card showed (`j5-chromium-j25-merged-3200`).
- *Why:* `web/src/components/jobs/JobDetail.tsx:68` computes the default tab on every render:
  `picked ?? (readyToLand(job) ? "review" : "overview")`. Merging makes `readyToLand` false, so
  the default flips under you. Two round-2 lanes each did the right thing and cancel each other.
- *Why it matters:* Land is the payoff. It now ends with a jump and silence, on the path almost
  everyone takes. A first-time user will wonder whether it worked.
- *Fix:* decide the opening tab once per job (a ref or state set on first load, reset when the job
  id changes, so "Next to land" still opens the next job on Review). Add an e2e that opens j_18
  from the Inbox, merges, and expects "Landed" to be visible. The current landing spec must be
  choosing the tab by hand.

**M2. Snooze's Undo toast usually does not appear; nor does "Sent" after rescuing a stuck agent.
(Fixed badly; every size; minutes)**
- *Saw:* tapped the clock on a Now row. The row went; no toast, no Undo. Chromium phone 3 of 3,
  Chromium desktop 1 of 1, WebKit 1 of 2 (`f4-cr-snoozed`, `desk-snooze`, `logs/s17.log`). A
  DOM observer saw no "Snoozed for" text at all in the failing runs, so it is not a short flash.
- *Why:* `web/src/components/tray/useTrayItems.ts:27` raises the toast in the `onSuccess` passed
  to `mutate()`. Those callbacks are dropped when the calling component unmounts first, and the
  row unmounts as soon as the queue's live event removes the item. Which wins is a race, which is
  why the engines differ.
- *Why it matters:* this was round 2's before-the-tag item 5: one tap on a 44 px clock at the
  thumb's edge hides a **blocking** approval for ten minutes. "1 snoozed" in grey at the end of
  the count line is easy to miss.
- *Fix:* raise the toast from somewhere that outlives the row: `mutateAsync().then(...)`, or the
  hook-level `onSuccess` in `useAttentionAction`. Same family, same fix: the "Sent: the agent has
  it" line is lost when the stuck banner goes and the message box moves; keep that state above
  the part that remounts. Then grep for other `mutate(…, { onSuccess })` calls made from rows that
  disappear on success (dismiss, allow from a row).

**M3. The first-run hint has a hole in it on a phone. (Polish, but it is the first thing on the
first screen; 390; minutes)**
- *Saw:* "…Needs you is what waits on you; Projects is", a blank line, "what each one is doing.
  Read more" (`j1-cr-phone-light-now`, `zero-chromium-now`). The inline "Read more" is 44 px tall
  and stretches its line. Same on the Projects hint.
- *Fix:* keep the 44 px target with vertical padding and a matching negative margin (or a
  pseudo-element), so the line box stays one line high.

## 4. SHOULD (clearly worth it; minutes unless said)

Ranked by how soon a new user meets them.

**S1. The demo contradicts itself in places a first-timer will look.** The demo is the first run
and the promo film.
- Board: "14 of 32 slots in use · 1 waiting for a slot". The waiting job's own reason is "waiting
  for a slot: 4 of 4 in use".
- Settings → Limits: "Running jobs at once: 0 = 32 now (automatic)" above "0: a quarter of the
  cores, at least 2" on an 18-core machine (the demo forces 32).
- The usage-limited job: "resets at 14:00" beside "Retry in 27 min (attempt 3)" at 20:40, with
  all eight rescue buttons open (R11 F13, not done) (`j4-cr-job-j_3`).
- Agents: "herdr 0.9.5-fake".
- *Fix:* make the scripted reasons use the instance's real limit and clock; fold rescue on a
  limited job as on a stuck one.

**S2. A job sent back for changes leaves its project. (hours)**
The fix job for Website's j_25 is `project_id 0`: it shows under Unfiled on Now and Projects,
titled "Make the changes the human asked for in review comments on job j_25." (with ".:" after it
in the project row, `desk-now-row-open`). `internal/jobs/comments.go:194` passes no project. So
"which project is busy" is wrong while a fix runs, and the title talks about you in the third
person. *Fix:* carry the parent's project; title it "Fix j_25: Round prices to the cent". Check
that the lead is not told twice.

**S3. Theme previews clip their own buttons on a phone.** "Give / job" wraps to two lines, "Chec"
and "23" are cut (`j8-webkit-settings-top`). It is the first card in Settings. Shrink the preview's
type or drop a button below 400 px.

**S4. The stuck banner still talks over the agent.** "Stopped without saying where it stands…"
sits above "I'm not sure how to proceed without changing herdr's event shape" (`j4-cr-stuck`). The
"Asked in its message" wording only triggers on a question mark. Use it whenever the last message
is prose newer than the last nudge.

**S5. On a phone, the oldest blocker can hide.** Now shows three rows; the stuck agent, blocking
for 39 minutes, was fifth. Show every Dangerous and Blocking row up to five, or end the list with
"4 more blocking" in the danger ink instead of the neutral "Review all 16".

**S6. Copy that reads wrong.**
- Since you left: "“Friday” · typed to the agent, not yet seen taken in". Say "sent; the agent has
  not picked it up yet".
- The job box by voice, after a quick tap locks recording: "Listening… release to finish". You
  have already released. Say "tap to finish", as Chat does (`voice-tap-phone-chat-250`).
- Dangerous decision: the reasons are printed under "If you choose → Allow (confirm)" and again
  under "The call", then a third time in the confirm (`sheet-phone-light-decide`). Keep "The
  call" and the confirm.
- Stutters left: "Can wait · Ready to land · … Ready to land: …" (Inbox rows); "Merged: Merged
  into main" (board card line); "Waiting on your answers: 1 open question" beside a "1 question"
  chip; the palette's dialog row repeats the job title twice.
- Settings: "Publish to your tailnet [default] Off (default)"; "T cycles the theme from anywhere"
  on a phone.

**S7. Review on a phone, three small things.**
- Line numbers are still 40x20 px targets (R11 F10).
- Each file header has an empty row holding one icon, and the second toolbar row starts a third
  of the way across (`j5-webkit-j24-review`).
- The composer's Save button sits flush against the fixed pager (`j5-webkit-composer`).

**S8. New project: Create is pushed below the fold** once the folder's facts appear (y=824 of 844).
Make the sheet's footer sticky.

**S9. Code comments are dim on changed lines** in Deep sea dark and Ember dark (3.6 to 4.1:1).
Lift the comment token a step on the added and removed backgrounds.

**S10. Palette leftovers.** For a one-word query, rank the manual above Send and Give. "help"
lists three shell panes above nothing useful.

**S11. Esc does not close an opened Now row** (it does in the Inbox).

## 5. LATER (written down, not asked for now)

- A "Today" line per project (R11 F14, O F-new 17): still the missing answer to "what did each do".
- The desktop decision screen's 450 px empty band between a short question and its choices.
- The phone header's machine popover: five unlabelled figures, and no hover title on touch
  (`j8-webkit-more`). The lead says the strip stays; labels inside the popover would not cost it.
- "Open in the Claude app" is still the loudest control on each project row.
- Ligatures in code (`!=` drawn as `≠`); Wrap breaking mid-word.
- Chat on a phone: the message box is 158 px wide and its placeholder wraps; the header is two rows.
- Once the hint is dismissed on a phone, nothing says "demo" (the chip is hidden below 400 px).
- WebKit draws the Voice select 23 px tall at phone size. This is desktop WebKit; check an iPhone.
- The project page's "Stop lead" still has the empty-square glyph the list lost.

## 6. Delight (small, costs no density)

1. **Let the Landed card be the moment** (after M1): scroll it into view on a phone and put focus
   on "Next to land →", so landing three jobs is tap, tap, tap. (minutes)
2. **Open a review on the first file not yet viewed**, not file 1. When the last one is ticked, say
   "All 10 viewed" and scroll to Land. (minutes)
3. **Tap the heartbeat on a phone** for "Live · last event 2 s ago". (minutes)
4. **Voice is better than its doors suggest.** "Heard (edit if it is wrong)" with project chips is
   the right design. Put the mic in the "+" sheet too: that is where a phone user gives jobs.
   (hours)
5. **Queue zero deserves a line of its own**: "Nothing needs you since 21:04." It is true, and it
   is the reason to use the product. (minutes)

## 7. Before the tag, in order

1. **M1**: latch the job sheet's opening tab; e2e for Land from the Inbox.
2. **M2**: snooze toast and the "Sent" line raised from where they survive; sweep for the pattern.
3. **M3**: the hint's line gap.
4. **S1**: the demo's four contradictions.
5. **S6**: the copy list (each is a string).
6. **S3**: theme previews at 390.
7. **S4**: stuck banner defers to the agent's last message.
8. **S2**: fix jobs keep their project and get a title.
9. **S7 and S8**: line targets, the file header's empty row, sticky Create.
10. **S5**: more blocking rows on a phone's Now.

Items 1 to 3 are the tag. 4 to 7 fit the same short pass. 8 to 10 can follow in `v0.2.1` without
embarrassment.

## 8. Release notes for v0.2.0 (as a user would want them)

**Crowsnest 0.2: run several projects from your phone, and land the work.**

v0.1 gave you jobs, a chat with the orchestrator and a terminal. v0.2 is built around one
question: what needs me?

- **Now.** A new home. One sentence says what waits on you; under it, the queue (dangerous and
  blocking first), one row per project, what happened since you left, and a box to give a job.
- **One queue for everything.** Questions, approvals, terminal dialogs, stuck or failed jobs and
  work ready to land, with the same labels everywhere: on Now, in the Inbox, in a tray on every
  other view, in the palette and in push notifications. Snooze what can wait.
- **Decide in two taps.** Each item opens on one screen: the question, what the agent wrote, what
  each choice does, and the buttons where your thumb is. It moves to the next one by itself, and a
  stray second tap cannot answer something you have not read.
- **Approvals you can read.** A tool call is shown as what it will do (the command, or the edit
  as a diff) with a risk level and the reason. Dangerous ones ask twice. Rules can allow the
  routine ones for a project.
- **Projects and leads.** Add a repository with a folder picker; it gets a standing lead that
  plans, hands work to agents in worktrees, and tells you only what it could not settle.
- **Review and land.** A diff viewer made for a phone: tick files as viewed, comment on a line and
  send the comments back as one message, then Merge, open a pull request, or discard. Crowsnest
  runs the project's check itself and says "Accepted" only when it passed on that commit.
- **Rescue without a terminal.** A stuck agent shows its last words and a reply box first; nudge,
  restart, compact and the rest are one fold below. A failed job can be given again.
- **Give a job from anywhere.** "+" in the header, `@project …` in the palette, or hold to talk
  and check what it heard before it starts.
- **It tells you when it cannot reach the server.** Sending, still sending, not sent and why;
  nothing is given twice.
- **Settings, Help and themes in the app.** One Settings view (limits, budgets, voice,
  notifications, publishing to your tailnet), the manual built in with a "?" where a word needs
  explaining, five themes in light and dark, and keyboard shortcuts throughout.
- **Also:** spend per job and per day, limits on how many agents run at once, a pause switch and
  do not disturb, attachments and photos, scheduled jobs per project, backup and restore,
  `crowsnest doctor`, and a demo (`crowsnest --demo --no-auth`) to try all of it on a made-up
  fleet.

I have not verified push notifications, Tailscale publishing, backup or the doctor in this round;
those lines come from `STATUS.md` and the manual, and the lead should strike any that are not
ready.

## 9. How it feels right now

It feels finished in the places you spend your time. Now tells the truth in one sentence, the
decision screen is fast and careful at once, review on a phone is something I would choose to do
rather than put off, and the numbers agree with each other wherever I checked. The surprises this
round were kind ones: voice works and is well designed, queue zero is a small reward, and the
offline states are honest. What is left is not confusion but dropped endings. You merge, and the
screen changes the subject. You snooze, and nothing answers. You rescue an agent, and it does not
say thank you. The work to make those moments exists; it is hidden by two races and one
recomputed default. Fix those three and the product says what it did every time you touch it,
which is what will make Jeff trust it at 11 pm on a phone.

## Not checked

- No real phone, no real herdr, Claude or ElevenLabs. Voice was a fake service and a fake
  microphone: the flow is verified, speech quality and iOS Safari are not.
- A dropped connection mid-stream: Playwright's offline switch does not cut an open stream to
  loopback, so the header stayed "LIVE" for 45 s in my test. That is my harness, not a finding;
  round 2's frozen-server test covers "Stalled". New requests failed correctly.
- The refused-Land card, focus after answering from a Now row, Firefox, tablets, landscape.
- The "Sent" line on a stuck job in WebKit (the job was no longer stuck when WebKit's turn came).
- The contrast pass measures text on screen at load in six views; it skips gradients and disabled
  controls.
- In my demo's throwaway state I answered about 15 items, merged j_18 twice (two instances) and
  j_25, sent j_24 and j_25 back, created a project and about 45 jobs, changed one limit and reset
  it, and snoozed and restored the queue. Both of my processes are stopped; ports 28310 and 28311
  are free.
