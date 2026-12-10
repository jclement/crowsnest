// Spoken replies give way to dictation: the queue's rules, the player, and the recorder that holds it.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { speakLocally, stopLocalSpeech } from "./earcons";
import { player, SpeechPlayer } from "./player";
import { emptyQueue, enqueueLine, holdQueue, MAX_WAITING, playFirst, releaseQueue, STALE_MS, type SpokenLine } from "./queue";
import { PushToTalkController } from "./recorder";

const line = (textId: string, at = 0): SpokenLine => ({ textId, text: textId, agent: "orchestrator", at });

describe("a held queue", () => {
  it("drops the line being said, keeps new ones waiting, and plays the fresh ones on release", () => {
    let step = enqueueLine(emptyQueue, line("saying"), 0);
    step = enqueueLine(step.state, line("old", 0), 0);
    step = holdQueue(step.state);
    expect(step.dropped.map((l) => l.textId)).toEqual(["saying"]);
    step = enqueueLine(step.state, line("new", STALE_MS), STALE_MS);
    expect(step.started).toBeNull();
    expect(step.state.current).toBeNull();
    step = releaseQueue(step.state, STALE_MS + 1);
    expect(step.dropped.map((l) => l.textId)).toEqual(["old"]);
    expect(step.started?.textId).toBe("new");
  });
});

describe("a Play pressed while held", () => {
  it("waits through a long dictation, and is not pushed out by new lines", () => {
    let step = playFirst(holdQueue(emptyQueue).state, line("pressed"));
    for (let i = 0; i < MAX_WAITING + 1; i++) step = enqueueLine(step.state, line(`new${i}`, STALE_MS * 2), STALE_MS * 2);
    expect(releaseQueue(step.state, STALE_MS * 2).started?.textId).toBe("pressed");
  });
});

describe("the player and dictation", () => {
  let play: ReturnType<typeof vi.spyOn>;
  let pause: ReturnType<typeof vi.spyOn>;
  beforeEach(() => {
    play = vi.spyOn(HTMLMediaElement.prototype, "play").mockResolvedValue();
    pause = vi.spyOn(HTMLMediaElement.prototype, "pause").mockImplementation(() => {});
    vi.spyOn(HTMLMediaElement.prototype, "load").mockImplementation(() => {});
  });
  afterEach(() => {
    player.stop();
    vi.restoreAllMocks();
  });

  it("stops at once, starts nothing until every hold is released", () => {
    const speaker = new SpeechPlayer();
    speaker.enqueue({ textId: "one", text: "one" });
    const first = speaker.hold();
    const second = speaker.hold();
    expect(pause).toHaveBeenCalled();
    expect(speaker.getSnapshot().current).toBeNull();
    expect(speaker.speakerState().speaking).toBe(true);
    speaker.enqueue({ textId: "two", text: "two" });
    speaker.playNow({ textId: "pressed", text: "pressed" });
    expect(play).toHaveBeenCalledTimes(1);
    first();
    first();
    expect(speaker.getSnapshot().current).toBeNull();
    second();
    expect(speaker.getSnapshot()).toMatchObject({ current: { textId: "pressed" }, queued: 1 });
  });

  it("is held from the press until the words are sent", async () => {
    let sent = () => {};
    const talk = new PushToTalkController(() => new Promise<void>((resolve) => (sent = resolve)), 0, () => {});
    player.enqueue({ textId: "reply", text: "reply" });
    talk.dispatch({ type: "press", at: 0 });
    expect(player.getSnapshot().current).toBeNull();
    player.enqueue({ textId: "later", text: "later" });
    talk.dispatch({ type: "micReady", at: 0 });
    talk.dispatch({ type: "release", at: 5000 });
    talk.dispatch({ type: "transcribed", text: "do it" });
    talk.dispatch({ type: "reviewDone" });
    expect(player.getSnapshot().current).toBeNull();
    sent();
    await vi.waitFor(() => expect(player.getSnapshot().current?.textId).toBe("later"));
  });

  it.each([
    ["cancelled", (talk: PushToTalkController) => talk.cancel()],
    ["refused the microphone", (talk: PushToTalkController) => talk.dispatch({ type: "micFailed", message: "no" })],
    ["left the page", (talk: PushToTalkController) => talk.dispose()],
  ])("resumes when the dictation is %s", (_, end) => {
    // The real recorder has no microphone in jsdom; its failure arrives later, after these.
    const talk = new PushToTalkController(async () => {}, 0, () => {});
    talk.dispatch({ type: "press", at: 0 });
    player.enqueue({ textId: "waiting", text: "waiting" });
    expect(player.getSnapshot().current).toBeNull();
    end(talk);
    expect(player.getSnapshot().current?.textId).toBe("waiting");
  });

  describe("and the spoken-job readback", () => {
    const spoken: { onend: (() => void) | null }[] = [];
    const cancel = vi.fn();
    beforeEach(() => {
      spoken.length = 0;
      cancel.mockClear();
      vi.stubGlobal("SpeechSynthesisUtterance", class { onend = null; onerror = null; });
      vi.stubGlobal("speechSynthesis", { cancel, speak: (utterance: { onend: null }) => spoken.push(utterance) });
    });
    afterEach(() => {
      stopLocalSpeech();
      vi.unstubAllGlobals();
    });

    it("holds replies until the readback has ended", async () => {
      const talk = new PushToTalkController(async () => void speakLocally("Create the job?"), 0, () => {});
      talk.dispatch({ type: "press", at: 0 });
      talk.dispatch({ type: "micReady", at: 0 });
      talk.dispatch({ type: "release", at: 5000 });
      player.enqueue({ textId: "reply", text: "reply" });
      talk.dispatch({ type: "transcribed", text: "fix it" });
      talk.dispatch({ type: "reviewDone" });
      await vi.waitFor(() => expect(talk.state.phase).toBe("idle"));
      expect(player.getSnapshot().current).toBeNull();
      spoken[0]?.onend?.();
      expect(player.getSnapshot().current?.textId).toBe("reply");
    });

    it("is cut off by a press of any microphone", () => {
      speakLocally("Create the job?");
      cancel.mockClear();
      const talk = new PushToTalkController(async () => {}, 0, () => {});
      talk.dispatch({ type: "press", at: 0 });
      expect(cancel).toHaveBeenCalled();
      talk.dispose();
      expect(player.held).toBe(false);
    });

    it("keeps a line that waited behind a readback when a press cuts the readback off", () => {
      speakLocally("Create the job?");
      player.enqueue({ textId: "waiting", text: "waiting" });
      const talk = new PushToTalkController(async () => {}, 0, () => {});
      talk.dispatch({ type: "press", at: 0 });
      expect(player.getSnapshot().current).toBeNull();
      talk.dispose();
      expect(player.getSnapshot().current?.textId).toBe("waiting");
    });

    it("keeps a waiting line when a new readback replaces an old one", () => {
      speakLocally("first");
      player.enqueue({ textId: "waiting", text: "waiting" });
      speakLocally("second");
      expect(player.getSnapshot().current).toBeNull();
      spoken[1]?.onend?.();
      expect(player.getSnapshot().current?.textId).toBe("waiting");
    });
  });
});
