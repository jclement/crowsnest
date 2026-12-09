import { afterEach, describe, expect, it, vi } from "vitest";
import { claimer } from "./claimer";
import { player } from "./player";
import { agentSpeakOn, onSayEvent, resetSpeakModeForTests, setAgentSpeak, setSpeakMode, speakModeOn } from "./speak";

afterEach(() => {
  vi.restoreAllMocks();
  resetSpeakModeForTests();
});

function spyPlayer() {
  vi.spyOn(claimer, "claim").mockResolvedValue(true);
  vi.spyOn(player, "unlock").mockImplementation(() => {});
  vi.spyOn(player, "stop").mockImplementation(() => {});
  return vi.spyOn(player, "enqueue").mockImplementation(() => {});
}

const say = (agent: string, textId: string) => ({ kind: "speak", text_id: textId, text: `from ${agent}`, agent });

describe("say events and the per-agent switches", () => {
  it("queues only the agents switched on, while the master is on", async () => {
    const enqueue = spyPlayer();
    setAgentSpeak("lead-website", true);
    await onSayEvent(say("orchestrator", "t_orch"));
    await onSayEvent(say("lead-website", "t_web"));
    expect(enqueue).toHaveBeenCalledTimes(1);
    expect(enqueue).toHaveBeenCalledWith(expect.objectContaining({ textId: "t_web", agent: "lead-website" }));
  });

  it("the master mute silences every agent, and keeps their switches", async () => {
    const enqueue = spyPlayer();
    setAgentSpeak("orchestrator", true);
    setSpeakMode(false);
    await onSayEvent(say("orchestrator", "t1"));
    expect(enqueue).not.toHaveBeenCalled();
    expect(agentSpeakOn("orchestrator")).toBe(true);
  });

  it("switching an agent on turns the master on (one tap to hear it), and remembers it per browser", () => {
    spyPlayer();
    expect(speakModeOn()).toBe(false);
    setAgentSpeak("lead-crowsnest", true);
    expect(speakModeOn()).toBe(true);
    expect(JSON.parse(localStorage.getItem("crowsnest-speak-agents") ?? "{}")).toEqual({ "lead-crowsnest": true });
    setAgentSpeak("lead-crowsnest", false);
    expect(agentSpeakOn("lead-crowsnest")).toBe(false);
    expect(speakModeOn()).toBe(true);
  });

  it("does not speak the orchestrator's relay of a lead that is spoken too", async () => {
    const enqueue = spyPlayer();
    setAgentSpeak("orchestrator", true);
    const relay = (textId: string) => ({ ...say("orchestrator", textId), echoes: ["lead-website"] });
    await onSayEvent(relay("t_alone")); // the lead is not spoken here: the relay is the only telling
    setAgentSpeak("lead-website", true);
    await onSayEvent(relay("t_echo"));
    await onSayEvent(say("lead-website", "t_lead"));
    await onSayEvent({ ...say("orchestrator", "t_two"), echoes: ["lead-website", "lead-other"] }); // one is unheard
    expect(enqueue.mock.calls.map(([line]) => line.textId)).toEqual(["t_alone", "t_lead", "t_two"]);
  });

  it("is off by default for every agent", async () => {
    const enqueue = spyPlayer();
    setSpeakMode(true);
    await onSayEvent(say("orchestrator", "t1"));
    await onSayEvent(say("", "t2"));
    expect(enqueue).not.toHaveBeenCalled();
  });
});

describe("one announcement is spoken once", () => {
  const at = (time: string, textId = "t1") => ({ ...say("orchestrator", textId), at: time });

  it("is not spoken by a page whose claim lost", async () => {
    const enqueue = spyPlayer();
    const claim = vi.spyOn(claimer, "claim").mockResolvedValue(false);
    setAgentSpeak("orchestrator", true);
    await onSayEvent(at("10:00"));
    expect(claim).toHaveBeenCalledTimes(1);
    expect(enqueue).not.toHaveBeenCalled();
  });

  it("is not claimed by a page that does not want it, so one that does can speak it", async () => {
    spyPlayer();
    setSpeakMode(true);
    await onSayEvent(at("10:00"));
    expect(claimer.claim).not.toHaveBeenCalled();
  });

  it("a replayed event is ignored; the same sentence (and text id) said again is spoken", async () => {
    const enqueue = spyPlayer();
    setAgentSpeak("orchestrator", true);
    await onSayEvent(at("10:00"));
    await onSayEvent(at("10:00"));
    expect(enqueue).toHaveBeenCalledTimes(1);
    await onSayEvent(at("10:05"));
    expect(enqueue).toHaveBeenCalledTimes(2);
  });

  it("is dropped when speaking is switched off while the claim is decided", async () => {
    const enqueue = spyPlayer();
    setAgentSpeak("orchestrator", true);
    const handled = onSayEvent(at("10:00"));
    setSpeakMode(false);
    await handled;
    expect(enqueue).not.toHaveBeenCalled();
  });

  it("keeps the order lines arrived in when a later claim is decided first", async () => {
    const enqueue = spyPlayer();
    let decideFirst: (won: boolean) => void = () => {};
    vi.spyOn(claimer, "claim")
      .mockReturnValueOnce(new Promise((resolve) => (decideFirst = resolve)))
      .mockResolvedValueOnce(true);
    setAgentSpeak("orchestrator", true);
    const first = onSayEvent(at("10:00", "t1"));
    const second = onSayEvent(at("10:01", "t2"));
    await Promise.resolve();
    expect(enqueue).not.toHaveBeenCalled();
    decideFirst(true);
    await Promise.all([first, second]);
    expect(enqueue.mock.calls.map(([item]) => item.textId)).toEqual(["t1", "t2"]);
  });

  it("a line that could not be queued does not silence the next", async () => {
    const enqueue = spyPlayer().mockImplementationOnce(() => {
      throw new Error("no audio");
    });
    setAgentSpeak("orchestrator", true);
    await expect(onSayEvent(at("10:00", "t1"))).rejects.toThrow("no audio");
    await onSayEvent(at("10:01", "t2"));
    expect(enqueue).toHaveBeenCalledTimes(2);
  });

  it("claims and chimes once for a replayed chime", async () => {
    spyPlayer();
    const chime = vi.spyOn(player, "chime").mockImplementation(() => {});
    setAgentSpeak("orchestrator", true);
    const event = { kind: "chime", agent: "orchestrator", pane_id: "w1:p1", at: "10:00" };
    await onSayEvent(event);
    await onSayEvent(event);
    expect(claimer.claim).toHaveBeenCalledTimes(1);
    expect(chime).toHaveBeenCalledTimes(1);
  });
});
