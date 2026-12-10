# Talk and listen

With an ElevenLabs API key, crowsnest has **talk mode**: you speak to the orchestrator or a lead,
and they answer in a sentence you hear. Without a key nothing here appears. The key stays on the
server; the browser can only ask to hear texts the server holds.

## Turn it on

Open **Settings → Voice**, paste your ElevenLabs API key (elevenlabs.io, Developers → API keys)
and press **Test and save**. crowsnest checks the key with ElevenLabs first and keeps it only if
ElevenLabs accepts it; talk mode is on at once, no restart. **Test and replace** swaps it for
another, **Remove** turns talk mode off. The key is never shown again, by the page or by any
request.

Where it is kept: on the server, in `<data-dir>/<session>.elevenlabs-key`, readable only by the
user crowsnest runs as. Agents run as that same user, so an agent could read it, as it could any
file of crowsnest's. Backups do not include it: after a restore, paste it again.

Or give it to crowsnest at start, in the environment (not the flag, which `ps` shows) or from a
file:

```sh
ELEVENLABS_API_KEY=… crowsnest
# or: crowsnest --elevenlabs-api-key-file ~/.config/crowsnest/elevenlabs (chmod 600)
```

A key given this way wins: Settings shows where it comes from, read-only, and you change it
there. The ElevenLabs address (`--elevenlabs-url`) can only be set at start, never from the app,
so nobody signed in can send the key somewhere else. A `--demo` instance does not take a key.

The microphone needs a secure context (HTTPS or localhost): on a phone, use `tailscale serve`
([Reach it from your phone](phone.md)). Spoken replies work over plain HTTP too.

## Speak mode vs the mic

Two separate things, often confused:

| | What it does | Where |
|---|---|---|
| **The mic** | **You talk.** What you say is transcribed and sent as a message. | The mic button beside **Send** in Chat, and on Now's job box |
| **Speak mode** | **They talk.** Each new reply's one-line summary is spoken aloud, wherever you are in the app. | The speaker switch in the header (**Speak replies: on/off**), remembered per browser |

You can use either without the other: dictate with speak mode off, or listen with the mic unused.

## Talking: the mic

1. In Chat (to the orchestrator or a lead), **hold the mic** and speak; or tap it to lock
   recording on, and tap again to stop. On a desktop, **hold Space**: anywhere outside a text field, and in the
   message box too, where a quick tap still types a space and a hold of about a third of a second
   starts talking (the space it typed is taken back). **Option+Space** (Ctrl+Space off a Mac) in the
   box talks at once.
2. The elapsed time shows as you speak; a recording can run five minutes (a warning comes in the
   last 30 seconds).
3. Let go. The transcript shows for a moment with **Cancel**, then is sent, marked as voice.

While you dictate, spoken replies stop and wait until what you said is sent or cancelled. A line
that was cut off is not repeated (its caption is in Chat); ones that arrived meanwhile play
afterwards, unless they are more than two minutes old. This covers crowsnest's own mic buttons and
keys, not your phone keyboard's dictation.

The first press asks for microphone permission. Giving a job by voice from Now is described in
[Give a job](give-a-job.md#by-voice).

**From any other view**, hold **Option+Space** (Ctrl+Space off a Mac) to talk to the orchestrator,
even while typing or in a terminal. A strip at the bottom shows the recording, then the transcript
with **Cancel**; a message says when it was sent. In Chat the same keys talk to the conversation on
screen. A terminal never gets this chord (there, Ctrl+Space would be a shell's or Emacs's set-mark).
The browser must have focus on crowsnest: a web page cannot hear keys while you are in another app,
or a chord that another app or the system (a launcher, an input-source switch) takes first.

### Hint words: what else goes to ElevenLabs

So that names are heard right ("Barreleye", not "barrel eye"), each recording goes to ElevenLabs
with up to 100 **hint words**:

- agents' names and projects' names;
- unusual words (capitalised words, identifiers) from the last 10 messages of the conversation you
  are talking to: what you typed and what the agent said. Dictated messages, answers and the
  terminal's screen are not read;
- unusual words from the newest job titles.

Anything that looks like a password, key or token is left out, but that is a guess from its shape:
a secret written as an ordinary word can get through. ElevenLabs charges 20% more for a
transcription that carries hints (its pricing page puts it at $0.05 an hour on $0.20). If it
refuses them, the recording is sent again without.

## Listening: speak mode

Every reply from a standing agent starts with `SAY: <one sentence>`; Chat shows that sentence as
the reply's caption with a play button. With speak mode on, each new reply's sentence (and
anything a job agent says with `crowsnest say`) is played, with a now-playing strip under the
header naming the speaker, with **Skip** and **Stop**. Lines queue, so two leads never talk at
once.

- **Per agent**: each agent's **Speak** switch in its Chat header chooses whose replies you hear.
  Job agents share one switch, **Job agents (say)**. Turning an agent on turns the header's switch
  on.
- **Voices**: account menu → **Settings** → **Voice** ([Open Voice settings](app:/settings#voice)): the instance's
  voice, a voice per agent (so you can tell leads apart by ear), the speed (0.8× to 1.5×) and the
  model (fast or higher quality).

Speech is made only when a browser asks to hear it, so with speak mode off nothing is spent.

## Sounds

With speak mode on, a short sound plays when the attention queue grows, so you hear that
something needs you without looking. The tray has its own **Arrival sound** switch.

## What can go wrong

- **"ElevenLabs refused that key"**: nothing was saved. Copy the key again; a restricted key
  needs access to voices, text to speech and speech to text.
- **The mic says it needs HTTPS**: you are on plain HTTP. Use `tailscale serve` or localhost.
- **Nothing is spoken**: is the header switch on, and is that agent's **Speak** switch on? A reply
  with `SAY: -` is deliberately silent.
- **iOS stops listening when the screen locks**: a web page cannot hold the microphone with the
  screen locked on iOS. For a long hands-free session, the Claude app's own voice mode on a Remote
  Control session may suit better ([Remote Control](remote-control.md)).
