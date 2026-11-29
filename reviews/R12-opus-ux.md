# R12 (Opus): usability, by using it (round 3 of 3, the last before v0.2.0)

Reviewed `main` at `448d17d` (binary `v0.1.0-545-g448d17d`) on 2026-11-28 by **using** demo
instances (`serve --no-auth --demo`, port 28320) through Playwright: Chromium and WebKit at 390x844
with touch, Chromium at 1440x900. Crowsnest light and dark throughout; Phosphor, Ember, High
contrast and Deep sea on some views.

Screenshots are named without `.png` and live in
`/private/tmp/claude-501/-Users-jsc-Work-crowsnest/05a5ab3d-6816-4021-973b-c306c3a77a2a/scratchpad/shots/`;
the scripts are in `../scripts/`. Times are automation times that include my scripts' fixed pauses,
so compare taps before seconds.

**Sizes:** **min** (minutes), **hrs** (hours), **day**. **What I did to the demos** and what I did
not check are at the end.

## Verdict

**Four MUST fixes, each small. With them, tag it.** Round 2's theme, one fact said one way, is
closed for counts: every surface matched the API on the starting data, after my changes, and with
41 jobs queued (section 2). All ten of round 2's Broken items are fixed as asked, one with a new
hole (N-B4). The four MUSTs:

| # | MUST | Size |
|---|---|---|
| M1 | Merge a job opened from its queue row and it ends in silence. The job jumps to Overview; the new Landed card is on Review; the old toast is gone. | min |
| M2 | Enter in the palette on "resume", "cancel j_999" or a mistyped "@project" starts a paid job. | min |
| M3 | Two confirmations round 2 added do not show: "Sent" after replying to a stuck agent, and the snooze toast with Undo on desktop Now. | min |
| M4 | "Your text is kept" is false once the New job sheet closes. | min–hrs |

M1 and M3 were reported done. The landing e2e cannot catch M1, because it taps "Review and land"
first, and that tap fixes the tab in place.

---

## 1. Round 2, item by item

O = R11 Opus, F = R11 Fable. "Tag n" is that review's before-the-tag list.

### Broken

| Item | Verdict | Evidence |
|---|---|---|
| O N-B1 the phone frame scrolls away | **Fixed** | 10 views in each engine: `scrollY` 0, header at 0. Chromium used real touch gestures; WebKit used `scrollTo` only |
| O N-B2 a sent-back job is "Ready to land" in the queue | **Fixed** | After sending j_18 back, the API, Now and the Inbox have no item for it. The board, header and palette say "Changes requested" (`rev-18-sent`) |
| O N-B3 / F B1 "running" means several things | **Fixed** | See section 2. What "running" includes is F6 |
| O N-B4 giving a job offline or to a frozen server | **Fixed, with a new hole** | Offline: "Not given…" and Retry; nothing is sent. Frozen: "Still sending…". Closing the sheet and giving the same text again made **one** job. But the text is lost on close (M4), and the palette has none of this (B4) |
| O N-B5 a missing job is a skeleton | **Fixed** | "There is no job j_999." in 177 ms on desktop (`missing_jobs_job_j_999`) |
| O N-B6 an answered item names the wrong project | **Fixed** | "Approval · Website · j_14 … Already denied." (`gap-answered`) |
| O N-B7 the picker raises the keyboard | **Fixed** | Focus is on the dialog, not the filter, in both engines. Not checked on a real phone |
| F B2 the Limits card is stale after a save | **Fixed** | 32 → save 5 → "Limit 5 at once" → Reset → 32, with no reload (`gap-limits`) |
| F B3 protocol text in Chat and the last message | **Fixed** | After answering q_8, Chat has no `[crowsnest` and no "You hold job" (`gap-chat`) |

That is nine rows for ten items: N-B3 and F B1 are the same bug.

### Before the tag

| Item | Verdict | Evidence |
|---|---|---|
| O tag 1, 3; F tag 2 | **See above** | N-B1; N-B4; B1 and B2 |
| O tag 2: one state everywhere | **Fixed** | Queue and counts above. "Not checked" is one word on j_25's chip, Land card and check card (`land-confirm`, `land-done`) |
| O tag 4 (F-new 1): one approval card and vocabulary | **Fixed for approvals** | "Allow …?" and the same label on Now, the tray and the decision screen; same labels in the palette. **Questions and dialogs still differ** on the decision screen (F5) |
| O tag 5 (F-new 2) / F tag 8 (F9): pane names | **Fixed** | Cards, message box, question chips ("worker j_15") and the palette's job rows use `j_N`. Pane names remain on Agents and the palette's agent rows. Also left: "Then stop job-25" in the merge confirm's folded details |
| O tag 6 (F-new 3) / F tag 1 (F1): "For" in "+" | **Fixed** | "For" comes first and remembers Website (`give-webkit-open`, `give-webkit-reopened`) |
| O tag 7 (F-new 6) / F tag 7 (F6): palette order and verbs | **Partly, and one part is unsafe** | Verbs work; "do not disturb" and "npm run test" rank correctly. But Give job is still first when nothing matches (M2), and two verbs aim badly (F1) |
| O tag 8: temp paths, VERDICT, protocol | **Fixed, small leftovers** | Short paths on the cards and project pages I opened; no "VERDICT:" in the text I read. Full paths remain in the merge confirm's folded details, j_25's timeline (`z-merged-desk`) and the New project field (`np2-form`) |
| O tag 9 (F-new 12 and N-B5 to B7) | **Fixed** | The limit field reads "0 = 32 now (automatic)" (`set-limits`) |
| O tag 10 (F-new 5, F-new 13) | **Mostly** | "Waits for Mobile's lead: it takes the job when it is free". `j`/`k` work on Now; focus moves to the next row after an answer; Esc closes the Inbox item. **Esc does not close an open Now row** (F9) |
| F tag 3: no protocol text; the demo says it is a demo | **Fixed** | "This is a demo: made-up projects…" on a phone |
| F tag 4 (F2): Ready to land opens on Review | **Fixed badly** | It opens on Review, then **leaves by itself** when the job stops being ready (M1) |
| F tag 5 (F4): snooze says so, with Undo | **Partly** | Works from the palette and the phone's Now. **Desktop Now rows: nothing, 2 of 2 tries** (M3). "N snoozed" opens the snoozed list |
| F tag 6 (F3): one list for a multi-select | **Fixed** | One checklist; the bar holds only the note link and Submit (`ans-multi`) |
| F tag 8 (F8, F9): paths, ids, the dialog headline | **Fixed** | The headline is "Run rm -rf dist && npm run build?" (`ans-edit-2`). Ids and paths: above |
| F tag 9 (F5): a failed job is a dead end | **Fixed** | "Give it again" opens with the brief filled; Dismiss says "Dismissed: j_9 is out of Needs you" (`failed-again`, `failed-dismissed`) |
| F tag 10 (F7, Delight 2): one tap per folder; Land ends on a line | **Picker fixed; Land not seen** | One tap goes into a folder. The Landed line exists but you are moved off it (M1) |

Lane A also says the "Merged: Merged into main" stutter is fixed. The Landed card is, but the
**board card still has it** (P1). Lane A's stuck-banner fix does not reach the demo's stuck job (F3).

---

## 2. One set of data, every surface

"Need / running / queued". *Start* is untouched demo data. *After* follows three approvals, a reply
to the stuck agent, a send-back, a merge and a dismissal. *Load* adds 40 jobs given to Mobile
through "+". *Load* also has three snoozed items, the Billing project and a limit of 7. The demo
raises new questions as it runs.

| Surface | Start | After | Load |
|---|---|---|---|
| API (projects plus Unfiled; attention total) | 16 / 9 / 1 | 10 / 14 / 1 | 10 / 14 / 41 |
| Now: sentence and badge | 16 | 10 | 10 |
| Now: project rows, added up | 16 / 9 / 1 | 10 / 14 / 1 | not added up |
| Inbox line, nav badge | 16, 16 | 10, 10 | badge 10; line not read |
| Tab title | 16 | 10 | not read |
| Phone tray bar | 16 | not read | 10 |
| Jobs chips (accessible names) | 16 / 9 / 1 | 10 / 14 / 1 | 10 / 14 / 41 |
| Projects rows plus the Unfiled line | 16 / 9 / 1 | 10 / 14 / 1 | not added up |
| Project pages | not read | not read | all 6 match the API; Mobile 1 / 2 / 39 |
| Slots line | 14 of 32 | 15 of 32 | 15 of 7 |
| Spend: Now's rows against the Jobs total | $36.93 = $36.93 | $36.46 = $36.46 | not added up |

"15 of 7" is true: I lowered the limit to 7 while 15 slots were in use. On *Start*, Agents' "19
agents" equals the sum of its workspaces. Labels and ids on the same data:

| Fact | Surfaces that agree | Surfaces that do not |
|---|---|---|
| Approvals (Dangerous, Blocking, Approval) | Now, Inbox, tray, decision screen, palette | none seen |
| A question that can wait | Now, Inbox, tray: "Can wait" | Decision screen: "Question" (F5) |
| A blocking question or dialog | Queue: "Blocking" | Decision screen: "Blocking question", and "Terminal dialog" with no "Blocking" (F5) |
| j_25 before landing | Queue, board, header: "Ready to land (not checked)"; Land card: "Not checked" | The palette's merge confirm says nothing about it (F2) |
| j_18 after the send-back | Board, header, palette: "Changes requested"; not in the queue | none seen |
| j_3 at its usage limit | Queue: "Stuck job" | Board: "Retrying" (F4) |
| j_22 waiting | Board and header: "Waiting for a slot" | Its reason says "4 of 4 in use"; the board says "14 of 32" (F8) |
| When j_9 failed | Now, Inbox, timeline: 5 h ago | Board: "active 1 min ago" (F7) |
| j_24 files viewed | Viewer and board: 2 of 10 | none. I had marked 3; the demo keeps editing files, so a mark may have cleared. I did not trace it |

---

## 3. The ten journeys (phone unless noted)

| Journey | Round 1 | Round 2 | Now |
|---|---|---|---|
| 1. Land on Now cold | 1.5 s; Projects at 1.3 screens | 130–180 ms; Projects at y=518 | 132 ms (Chromium), 204 ms (WebKit). Projects at y=551, Since you left 1274, job box 1658. Says it is a demo |
| 2. Give a job, typed | Scroll + 3 taps, 2.2 s | 3 taps, 0.7 s, no project | "+", type, Give: 0.7 s **with** a project picked, ending on "Given to Website's lead · Open j_26" |
| 2. Palette, voice | No project; voice not run | `@mobile …`, 2.3 s; not run | `@mobile …`, 2.2 s. An unknown `@name` is misrouted (M2). Voice: no key, not run |
| 3. Dangerous approval, Now | 3 taps, 1.5 s | 3 taps, ~1.6 s | 3 taps, 2.2 s including 1.9 s of my pauses. Focus moves to the next row |
| 3. Approval, question, tray | 2 taps; a double-tap trap | 2 taps; safe | 2 taps for an approval and a question; a double tap answers one. The tray takes 3 (bar, row, Allow). A ghost item flashes (B1) |
| 4. Stuck agent | 2 taps; the reason under 7 buttons | 2 taps; Reply first | 2 taps from Now. The reply works and the job goes to Running, but **nothing says it was sent** (M3) |
| 5. Review and send back | First code line y=1098 (Fable) | Phone y=562; desktop y=546 (Fable) | Phone: first code row at about y=560. Viewed advances. Desktop: click a line, `c`, type, ⌘Enter; the composer is on screen (y 626–706). Sending back also jumps to Overview (M1) |
| 5. Land | 5 taps, 6.4 s | 3 taps, 2.4 s | **3 taps, 2.5 s, then silence** (M1) |
| 6. Five projects | Counts only | Counts only | Which is on fire: clear. What each did today: still a number (D3) |
| 7. New project, picker | 4 taps, 3.7 s | 5 taps, 4.7 s | 6 taps, 4.4 s, one folder level deep. It said "Project Billing created" and offered Trust on its page |
| 8. Settings | 2 taps; broke the header | 2 taps via More | 2 taps via More; Limits, Tailnet and Voice open on their section. The palette offers "Theme: Ember" first; I did not time a theme change |
| 9. "Accepted" | Palette only | 1 tap | 1 tap on "?" beside the check. Asking the palette "what does accepted mean" leads with the manual; "accepted" alone leads with a job that was *not* accepted |
| 10. The palette for all of it | Many gaps | No job verbs | Nudge, merge, cancel, reply and snooze all work. The risks are M2, F1 and F2 |

**Load:** 40 jobs went through "+" without a failure. The titles included 140 X's, a 220-character
sentence, Chinese with emoji, and HTML. No sideways scroll on Jobs, Now or Projects at either size;
content showed in 57–285 ms (`load-phone-long`, `load-desktop-long`).

---

## 4. MUST, before the tag

**M1. A merge opened from its queue row ends in silence.** (seen at 390 in WebKit; all sizes by
the code; **min**)
*Saw:* `land-confirm`, then `land-done`, then `tabjump-landed-card`.
- From the Inbox: Round prices → Merge → Yes, merge. The job jumps to **Overview** at "Result".
  The only sign is the chip changing to "Merged", and there is no toast. "Merged into main…" is on
  Review, where you just were.
- *Cause:* `JobDetail.tsx:68` computes `picked ?? (readyToLand(job) || … ? "review" : "overview")`
  on every render. Merging makes `readyToLand` false, so the tab changes. Lane A added the default
  tab; lane B removed the toast.
- The same line moves you after a send-back on the desktop (`rev-18-sent`). By the code, **any
  change that ends "ready" pulls you off the diff**. I did not test that with a comment
  half-written.
- *Fix:* choose the default tab once per job, when it first loads, and keep it. Also make a merged
  job open on Review, so the Landed card is what you find later.
- *Test:* in the landing e2e, open j_25 from its queue row, **tap no tab**, merge, and expect
  Review selected and "Merged into main" visible.

**M2. Enter in the palette can start a paid job you did not ask for.** (seen at 1440; **min**)
*Saw:* `ent-cancel999`, `ent-resume`, `ent-nosuch`. Each started a real job, with no confirmation.

| Typed, then Enter | What happened |
|---|---|
| `cancel j_999` (no such job) | j_28, "cancel j_999", given to the orchestrator |
| `resume` | j_29, "resume" |
| `@nosuch fix it` | j_30, "fix it", to the **orchestrator**. The mistyped project was dropped without a word |

I did not press Enter on these, but Give job was also first for `zzzz`, `dismiss` and
`give it again` (as "it again").
- *Cause:* in `lib/palette.ts`, `if (groups.length === 0) return [… made …]` runs before the rule
  that puts Give job last for one or two words. An unknown `@slug` falls through to the
  orchestrator. Lane B reported "never first for one or two words".
- *Fix:*
  1. When nothing matches one or two words, or a `<verb> j_N`, make Enter open the full job form
     with the text filled in. Reordering is not enough: Send to orchestrator would become Enter.
  2. For an unknown `@name`, show "No project called @nosuch" and no Give row.
  3. Read "give it again" as a search, or leave it out of the `give` prefix.
- *Test:* unit tests for each row in the table. No one- or two-word query may have a `giveJob` or
  `ask` command as its first row.

**M3. Two confirmations from round 2 do not show.** (**min**)
*Saw:* `stuck-2`, `race-stuck`, `snooze-toast-desktop`; compare `sent-j_3`, `snooze-toast-phone`.
- **Reply to the stuck agent (390, both engines):** the server answered 200 after 69 ms, but no
  "Sent" line appeared in 5 s of watching. The same box does show it on j_3 and j_24, which keep
  their place on the page.
- **Snooze from a desktop Now row:** no toast and no Undo, 2 of 2 tries, though the item was
  snoozed. A blocking item can disappear without a word. It did work on the phone's Now and from
  the palette, so it may depend on timing.
- *Likely cause (from the code; not proven):* both confirm in an `onSuccess` passed to `mutate()`.
  React Query skips that callback if the component unmounts first. The stuck job's box moves when
  the job goes to Running, and a snoozed row disappears. `onError` is passed the same way, so a
  failure could be silent too.
- *Fix:* confirm from something that does not unmount: the `useMutation` options, or
  `mutateAsync(…).then(…)`. The moved box must also re-read `lastSent`, which it reads only when it
  mounts. Then check other rows and cards that go away when you act on them. Start with
  `useSnooze` (`useTrayItems.ts`) and `JobMessageBox.tsx`.
- *Test:* e2e on desktop Now (snooze, then Undo) and on stuck j_6 (reply, then "Sent" visible).

**M4. "Your text is kept" is not true once the sheet closes.** (seen at 390 in WebKit; **min–hrs**)
*Saw:* `give-webkit-offline`, then `give-webkit-reopened`.
- Offline, "+" says "Not given… Your text is kept; give it again when the connection is back."
  Press Esc and open "+" again: **the box is empty.** Only the project is remembered. The
  frozen-server message also says "your text is kept".
- Now's job box also loses a half-written brief when you visit Jobs and come back.
- *Fix:* keep one draft in `sessionStorage` for "+" and Now's box, and clear it when a job is
  given. If that is too much for this pass, change both messages to "Keep this open: closing it
  loses your text." Do not ship the current promise.
- *Test:* offline give → Esc → reopen → the text is there.

---

## 5. Broken, but not MUST (all SHOULD)

**B1. Allowing an approval flashes a false "Blocking" dialog.** (seen at 390; **hrs**)
*Saw:* `tray-3`. In a timed run, 3 of 3 approvals did it, for 0.3–0.75 s (`s09-races.mjs`).
- Allow `npm run test:links`, and "Dialog: Fix the broken links the link check found · Blocking"
  takes a place in the queue, then goes. The rows move under your thumb.
- *Cause:* `addDialogs` (`internal/attention/model.go`) hides a pane's dialog only while its
  approval is pending. Once allowed, the pane still reports a dialog until the next fleet update.
  With real herdr the gap may be longer. I did not check whether it can send a push; check that
  first.
- *Fix:* ignore a pane's dialog for a few seconds after its approval is answered, **unless the
  dialog has changed**. A real follow-up dialog must not be hidden, so do this only with a Go test
  for that case. Otherwise leave it for after the tag.

**B2. Offline, job messages and Chat say nothing, then send by themselves.** (390, WebKit; **hrs**)
*Saw:* `off-message`, `off-chat`.
- Offline for 3 s: the text stays, Send is greyed out, and nothing explains why. When the
  connection returned, the job message went ("Queued: …") and Chat's box cleared by itself. A later
  decision screen quoted the Chat line, so it was sent (`z-decide-desk`).
- You could give up, use the terminal, and have the message sent as well.
- *Fix:* reuse the job form's offline check: "Not sent: this browser is offline", with Retry. Send
  nothing later unless the person asks.

**B3. Offline, a Settings save does the same.** (390, WebKit; **min**, with B2)
*Saw:* `set-limit-offline`. The field greyed out with no message, and the new limit applied when
the connection returned. A silent, delayed limit change is worse than an error.

**B4. An offline give from the palette loses the brief.** (390, WebKit; **min**)
*Saw:* `pal-webkit-offline`. The palette closes, a toast says "The job was not created", and the
text is gone. *Fix:* on failure, open the job form with the text and project filled in.

---

## 6. Friction

Ranked by how much each hurts. F1 to F5 and F7 to F10 are SHOULD; F6 is LATER.

**F1. Palette verbs can aim at the wrong thing.** (1440; **min**)
- `nudge` + Enter nudged **j_15**, which was waiting for *my* answer, not stuck j_6
  (`ent-nudge`). *Fix:* stuck jobs first; leave out jobs waiting on you.
- `stop lead` leads with "Cancel j_4…" (`ent-stoplead`). It does ask first. *Fix:* if "stop" is
  followed by "lead", offer the lead.
- Cancelling **queued** j_22 says "Esc is sent to the agent; its pane stays open"
  (`ent-cancel22`). It has no agent yet. *Fix:* "It has not started; it leaves the queue."

**F2. Merging from the palette hides what the Land card shows.** (1440; **min**)
*Saw:* `ent-merge`. The Land card says "Check: Not checked" and "1 of 1 committed files not
viewed". The palette's confirm says neither, and says "the main checkout's branch" where the card
says `main`. *Fix:* show the same facts line, or make Merge open the Land card.

**F3. The stuck banner still contradicts the demo's stuck agent.** (390; **min**)
*Saw:* `stuck-1`. "Stopped without saying where it stands" sits above "I'm not sure how to proceed
without changing herdr's event shape." The new "Asked in its message" wording needs a question
mark, and this message has none; the unit test's copy adds "Should I?". *Fix:* when there is any
last message, use "Stopped without declaring a state; its last message is below".

**F4. A usage-limited job says several things.** (390 and 1440; **min**; R11 F13, not reached)
*Saw:* `limit-j3`. "Resets at 14:00" (at 20:30), "Retry in 2 min (attempt 2)", and "crowsnest
resumes it at the reset by itself". The queue says "Stuck job"; the board says "Retrying". *Fix:*
one sentence with one time, one label, and a demo reset time in the future.

**F5. The decision screen has its own labels for questions and dialogs.** (390 and 1440; **min**)
*Saw:* `ans-multi`, `ans-edit-2`, `z-decide-desk`. The queue's "Can wait" and "Blocking" become
"Question", "Blocking question" and "Terminal dialog". *Fix:* show the queue's label first, then
the kind as a second chip.

**F6. "Running" includes Waiting and In review jobs. LATER.** (all sizes; **hrs**)
The 9 running jobs on the starting data include j_7 ("Waiting") and j_19 ("In review"). Every
surface agrees, so nothing conflicts, but the cards use different words. Either say "active", or
define it in the manual. Not now: it would touch every count.

**F7. The board gives finished jobs the wrong age.** (1440; **min**)
On the starting data, j_9 is "Failed · 5 h ago" on Now but "active 1 min ago" on the board. j_8 is
"2 h ago" against "1 min ago". *Fix:* on finished cards, show "finished 5 h ago" from `settled_at`.

**F8. The demo says "4 of 4 in use" beside "14 of 32 slots in use".** (390 and 1440; **min**)
*Saw:* `queued-j22`, `facts-fresh-desk-jobs`. It is a fixed string in
`internal/jobs/demo_landing.go:281`, and a new user will read it as a bug. *Fix:* give the demo
job a reason that is true there.

**F9. Esc does not close an open row on Now.** (1440; **min**)
*Saw:* `kb-now-open`. `j` and Enter open it; Esc leaves it open and focus stays inside. Esc works
in the Inbox. *Fix:* close the row and put focus back on it.

**F10. A missing decision is a dead end.** (390, WebKit; **min**)
*Saw:* `missing_decide_item_question_q_999`. "Could not load q_999: No such question." offers only
Retry, which cannot help. *Fix:* no Retry on a 404; link to the Inbox and Now, as answered items do.

---

## 7. Polish

P1 to P3 are SHOULD, because they affect what you read. The rest are LATER. All are **min**.

- **P1. "Merged: Merged into main (merge commit, …)"** is still on the board card
  (`facts-after-desk-jobs`). Drop the first "Merged:".
- **P2. "Sending “Send answer”…"** names the button, not your answer (`off-answer`).
- **P3. Ligatures in the diff.** `===` is drawn as one long glyph (`rev-24-viewed`). A reviewer
  needs the real characters. Use `font-variant-ligatures: none` on code.
- **P4.** The phone's first-run hint has a gap above its last line; the link's tap height seems to
  stretch the line (`c-chromium-phone-light-now-1`).
- **P5.** The phone's file header still gives one comment icon its own row (`rev-24-1`).
- **P6.** On a phone, Appearance still says "T cycles the theme from anywhere", and its previews
  cut off "Give job" and "Check…" (`c-webkit-phone-dark-settings`).
- **P7.** The New project form's directory suggestions still include job worktrees
  (`job-120-checkout-redesign`). I read them from the page; I did not open the list.
- **P8.** With a short question, the desktop decision screen still leaves a large gap above the
  answers (`z-decide-desk`).
- **P9.** "Untick to answer the question yourself" sits beside a box that is already unticked
  (`np2-form`).

## 8. Delight

All LATER. None costs density.

- **D1. Finish the Landed card.** Once M1 makes it visible, j_25's card reads "$2.87 · 2h 01m from
  brief" with no file count (`tabjump-landed-card`). Save the count before the worktree goes, so it
  can say "1 file +11 −0". No other job was ready, so I did not see "Next to land". (min–hrs)
- **D2. Mark the last blocking answer.** The decision screen's "7 left" could say "Nothing is
  blocking now; 5 can wait" when that becomes true. (min)
- **D3. A "Today" line for each project**: "landed 1, sent 1 back, waiting on you: the hero". It is
  what journey 6 still lacks, and it needs server work. (hrs)

---

## 9. The ten changes I would make before the tag, in order

Items 1 to 4 are the MUSTs. If the pass runs short, stop after them and tag. Items 5 to 10 are
SHOULD, with the safest first.

1. **M1**: choose the job's tab once; merged jobs open on Review; fix the e2e. (min)
2. **M2**: Enter never gives or sends for one or two words, or for a verb with a missing job; an
   unknown `@name` is an error. (min)
3. **M3**: confirm from code that outlives the row or box; e2e for the stuck reply and the desktop
   snooze. (min)
4. **M4**: keep the draft, or stop promising to. (min–hrs)
5. **P1, P2, F8**: three wording fixes. (min each)
6. **F1, F2**: nudge picks stuck jobs; a queued job's cancel text is true; the palette's merge
   shows the Land card's facts. (min each)
7. **P3**: no ligatures in code. (min)
8. **F3, F5, F7**: the stuck banner, the decision labels, the finished time. (min each)
9. **B2, B3, B4**: one offline rule for messages, Chat, Settings and the palette. (hrs)
10. **F9, F10**: Esc on Now; a way out of a missing decision. (min each)

**B1, the ghost dialog, is left off on purpose.** A rushed fix could hide a real dialog, which is
worse than a flash of less than a second. Check the push question now, and move B1 up only if it
can send one.

## 10. How it feels right now

It feels like a product I would trust with a morning's work. The numbers now agree everywhere I
looked, so I stopped checking them. Answering is quick and safe, reviewing on a phone is
comfortable, and a frozen server tells you what is happening when you give a job. Fifty-odd jobs
did not slow it down. What is left is in the moment just *after* you act. You merge, and the screen
moves away from the message. You reply to a stuck agent, and nothing says it went. You snooze on
the desktop, and the row just goes. You press Enter on a typo, and a paid job starts. These are the
moments that decide whether you trust a tool running agents for you. The four MUST fixes cover
them, and three of the four should take minutes. After that, I would tag it.

## What I did, and what I did not check

**What I did to the demos.** I ran four in turn, all on port 28320 with throwaway state. Across
them I gave about 47 jobs, 40 of them the load test. I also answered, replied, nudged, snoozed,
sent j_18 back, merged j_25, dismissed j_9, created the Billing project and changed a limit. I
froze my own demo with SIGSTOP for about 13 s, then resumed it. All four are stopped and the port
is free. I unset `ELEVENLABS_API_KEY`, as the earlier rounds did, so the demo could not spend
credit. Each demo logged "Tailscale name allowed as a host"; that is the binary's own detection,
and I ran no tailscale command.

**One refused request.** For the load test I first sent one job straight to the API. It was refused
(403: the `X-Crowsnest` header was missing). I did not add the header; I gave all 40 jobs through
the "+" form.

**The repository.** This file is the only thing I wrote there. Near the end, `git status` also
showed four changed files in `web/screenshots/`, `internal/jobs/e2e-codex-285e0ac3d8/` and
`reviews/R12-codex.md`. They are not mine, and I left them alone. **Check the first two before
tagging.**

**Not checked:**
- Voice, a real phone, Firefox, tablets, landscape, real herdr or Claude, push notifications.
- Connections that are slow but working. I tested only offline and a frozen server, and the frozen
  server only with Give job.
- Offline approvals and line comments; a refused Land; queue zero; the Discard and PR buttons.
- Answering from the docked desktop tray. I used the phone's tray.
- Clicking Undo on the phone's snooze toast. I saw it there, and used Undo only from the palette.
- Every theme on every view, and whether other actions have M3's cause.
