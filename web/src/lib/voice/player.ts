// The speech player: one queue of server-held texts to play, in order, through one <audio>
// element, plus the short local chime for a reply with nothing to say aloud. The queue's rules
// (first come first served across agents, nothing older than two minutes spoken late, skip,
// stop) are lib/voice/queue.ts; this class only plays what it says is current.
//
// Autoplay policy: browsers (Safari above all) let a page start audio only from a user gesture,
// and an <audio> element that has played once inside a gesture may play again later without one.
// So unlock() must be called synchronously inside a click (the talk-mode toggle, "Read aloud"):
// it plays a moment of generated silence through the element and resumes the AudioContext the
// chime uses. If a later play is still refused, the player says so ("blocked") and the next tap
// on its Play button unlocks it again.
//
// While the human dictates (recorder.ts takes a hold) nothing is spoken; see queue.ts for what
// becomes of the lines.
import { useSyncExternalStore } from "react";
import { speechUrl } from "../api";
import { advanceQueue, clearQueue, emptyQueue, enqueueLine, holdQueue, playFirst, releaseQueue, type QueueState, type QueueStep, type SpokenLine } from "./queue";

export interface SpeechItem {
  textId: string;
  /** The sentence, shown as the caption while it plays. */
  text: string;
  /** Playback rate for this item (a preview); otherwise the saved settings' rate. */
  rate?: number;
  /** Who is speaking ("orchestrator", "lead-<slug>", "" for a job agent or the app itself). */
  agent?: string;
  /** When it arrived (ms); now when omitted. */
  at?: number;
}

export interface PlayerSnapshot {
  current: SpokenLine | null;
  queued: number;
  /** The browser refused to start audio without a gesture; a tap on Play fixes it. */
  blocked: boolean;
  /** The last item could not be played (the server or the network failed it). */
  failed: boolean;
}

export class SpeechPlayer {
  /** The saved settings' playback rate (the part of the chosen speed ElevenLabs cannot do). */
  rate = 1;
  private audio: HTMLAudioElement | null = null;
  private context: AudioContext | null = null;
  private queue: QueueState = emptyQueue;
  /** The clock, replaceable in tests. */
  now: () => number = () => Date.now();
  private snapshot: PlayerSnapshot = { current: null, queued: 0, blocked: false, failed: false };
  private readonly listeners = new Set<() => void>();
  private silentUrl: string | null = null;
  /** Something has played here, so the browser lets this page play again. */
  private hasPlayed = false;
  /** How many recordings are asking for quiet. */
  private holds = 0;

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  };

  getSnapshot = () => this.snapshot;

  /** What decides whether this page or another of the browser's speaks a line (claims.ts). */
  speakerState(): { speaking: boolean; ready: boolean } {
    const { current, blocked } = this.snapshot;
    // Typed as always there, but not in older browsers: those go by what has played.
    const activation = navigator.userActivation as UserActivation | undefined;
    // Held, this page still ranks as the speaker, so another tab does not talk over the dictation.
    return { speaking: this.holds > 0 || (current !== null && !blocked), ready: !blocked && (this.hasPlayed || activation?.hasBeenActive === true) };
  }

  /** Call inside a user gesture: lets later plays start without one. */
  unlock(): void {
    const audio = this.element();
    if (!this.snapshot.current) {
      audio.src = this.silence();
      void audio.play().catch(() => {});
    }
    try {
      this.context ??= new AudioContext();
      void this.context.resume().catch(() => {});
    } catch {
      // No Web Audio: the chime stays silent, speech still plays.
    }
    if (this.snapshot.blocked) {
      this.update({ blocked: false });
      if (this.snapshot.current) void this.start(this.snapshot.current);
    }
  }

  /** Adds an item to the queue; it plays when every line before it has (or now, if idle). */
  enqueue(item: SpeechItem): void {
    this.apply(enqueueLine(this.queue, this.line(item), this.now()));
  }

  /** Plays item now, in place of what is playing (a play button, Read aloud, Preview). */
  playNow(item: SpeechItem): void {
    if (this.holds === 0) this.audio?.pause();
    this.apply(playFirst(this.queue, this.line(item)));
  }

  /** Skips what is playing: the next line that is still fresh plays. */
  skip(): void {
    this.audio?.pause();
    this.apply(advanceQueue(this.queue, this.now()));
  }

  /** Stops what is playing and clears the queue. */
  stop(): void {
    this.queue = clearQueue(this.queue).state;
    this.silenceNow();
    this.update({ current: null, queued: 0, blocked: false });
  }

  /** Whether someone is dictating (or a readback is being spoken): no other sound should start. */
  get held(): boolean {
    return this.holds > 0;
  }

  /**
   * Quiet, now, until the returned function is called (the human is dictating). What was being
   * said is dropped; lines that arrive wait. Several holds may overlap: the last release resumes.
   */
  hold(): () => void {
    if (this.holds++ === 0) {
      const wasCurrent = this.queue.current !== null;
      this.apply(holdQueue(this.queue));
      if (wasCurrent) {
        this.silenceNow();
        this.update({ blocked: false });
      }
    }
    let released = false;
    return () => {
      if (released) return;
      released = true;
      if (--this.holds === 0) this.apply(releaseQueue(this.queue, this.now()));
    };
  }

  /** Two soft notes: a reply arrived with no SAY line. */
  chime(): void {
    const context = this.context;
    if (this.holds > 0 || !context || context.state !== "running") return;
    const now = context.currentTime;
    [660, 880].forEach((frequency, i) => {
      const oscillator = context.createOscillator();
      const gain = context.createGain();
      oscillator.frequency.value = frequency;
      gain.gain.setValueAtTime(0.0001, now + i * 0.12);
      gain.gain.exponentialRampToValueAtTime(0.12, now + i * 0.12 + 0.02);
      gain.gain.exponentialRampToValueAtTime(0.0001, now + i * 0.12 + 0.25);
      oscillator.connect(gain).connect(context.destination);
      oscillator.start(now + i * 0.12);
      oscillator.stop(now + i * 0.12 + 0.3);
    });
  }

  private silenceNow(): void {
    if (!this.audio) return;
    this.audio.pause();
    this.audio.removeAttribute("src");
    this.audio.load();
  }

  private line(item: SpeechItem): SpokenLine {
    return { textId: item.textId, text: item.text, agent: item.agent ?? "", at: item.at ?? this.now(), rate: item.rate };
  }

  /** Takes a queue step: shows the new state and starts the line that became current. */
  private apply(step: QueueStep): void {
    this.queue = step.state;
    if (step.started) {
      this.update({ current: step.started, queued: step.state.waiting.length, failed: false, blocked: false });
      void this.start(step.started);
      return;
    }
    if (!step.state.current) {
      this.update({ current: null, queued: 0 });
      return;
    }
    this.update({ queued: step.state.waiting.length });
  }

  private next(): void {
    this.apply(advanceQueue(this.queue, this.now()));
  }

  private async start(item: SpokenLine): Promise<void> {
    const audio = this.element();
    // Assigning src streams: the browser starts playing once the first MP3 frames have arrived,
    // while ElevenLabs is still generating the rest (the server flushes each chunk through).
    audio.src = speechUrl(item.textId);
    // After src: loading a new source resets playbackRate to defaultPlaybackRate.
    audio.defaultPlaybackRate = audio.playbackRate = item.rate ?? this.rate;
    audio.preservesPitch = true;
    try {
      await audio.play();
    } catch (error) {
      if (this.snapshot.current !== item) return; // stopped or replaced meanwhile
      if (error instanceof DOMException && error.name === "NotAllowedError") {
        this.update({ blocked: true });
        return;
      }
      // A load failure also fires `error`, which moves on; nothing more to do here.
    }
  }

  /** The one audio element, in the document (hidden) so tests can find it. */
  private element(): HTMLAudioElement {
    if (this.audio) return this.audio;
    const audio = document.createElement("audio");
    audio.preload = "auto";
    audio.hidden = true;
    audio.dataset.testid = "speech-audio";
    audio.addEventListener("ended", () => {
      if (this.snapshot.current) this.next();
    });
    audio.addEventListener("error", () => {
      if (!this.snapshot.current) return; // the src was cleared by stop()
      this.next();
      this.update({ failed: true });
    });
    audio.addEventListener("playing", () => {
      this.hasPlayed = true;
    });
    document.body.appendChild(audio);
    this.audio = audio;
    return audio;
  }

  /** 50 ms of silent 8 kHz mono WAV, as a blob URL (the CSP allows blob: media, not data:). */
  private silence(): string {
    if (this.silentUrl) return this.silentUrl;
    const samples = 400;
    const buffer = new ArrayBuffer(44 + samples * 2);
    const view = new DataView(buffer);
    const text = (offset: number, value: string) => [...value].forEach((c, i) => view.setUint8(offset + i, c.charCodeAt(0)));
    text(0, "RIFF");
    view.setUint32(4, 36 + samples * 2, true);
    text(8, "WAVEfmt ");
    view.setUint32(16, 16, true);
    view.setUint16(20, 1, true); // PCM
    view.setUint16(22, 1, true); // mono
    view.setUint32(24, 8000, true);
    view.setUint32(28, 16000, true);
    view.setUint16(32, 2, true);
    view.setUint16(34, 16, true);
    text(36, "data");
    view.setUint32(40, samples * 2, true);
    this.silentUrl = URL.createObjectURL(new Blob([buffer], { type: "audio/wav" }));
    return this.silentUrl;
  }

  private update(patch: Partial<PlayerSnapshot>): void {
    this.snapshot = { ...this.snapshot, ...patch };
    this.listeners.forEach((listener) => listener());
  }
}

/** The app's one player. */
export const player = new SpeechPlayer();

/** The player's state, for components. */
export function usePlayer(): PlayerSnapshot {
  return useSyncExternalStore(player.subscribe, player.getSnapshot, player.getSnapshot);
}
