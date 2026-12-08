// Which keys talk: Chat's Space and chord, and the orchestrator's chord, which must be exact
// because it is taken even from a terminal.
import { afterEach, describe, expect, it } from "vitest";
import { isChatFieldHoldKey, isChatTalkKey, isOrchestratorTalkChord, type TalkKeyInput } from "./talkKeys";

const press = (init: Partial<TalkKeyInput> = {}): TalkKeyInput => ({
  code: "Space",
  metaKey: false,
  ctrlKey: false,
  altKey: false,
  shiftKey: false,
  target: document.body,
  ...init,
});

/** An element of this tag, inside a parent with this role. */
function element(tag: string, role?: string): HTMLElement {
  const parent = document.createElement("div");
  if (role) parent.setAttribute("role", role);
  const child = document.createElement(tag);
  parent.appendChild(child);
  document.body.appendChild(parent);
  return child;
}

afterEach(() => {
  document.body.innerHTML = "";
});

describe("isOrchestratorTalkChord", () => {
  it("is Option+Space on a Mac and Ctrl+Space elsewhere, and not the other way round", () => {
    expect(isOrchestratorTalkChord(press({ altKey: true }), true)).toBe(true);
    expect(isOrchestratorTalkChord(press({ ctrlKey: true }), true)).toBe(false);
    expect(isOrchestratorTalkChord(press({ ctrlKey: true }), false)).toBe(true);
    expect(isOrchestratorTalkChord(press({ altKey: true }), false)).toBe(false);
  });

  it("is never plain Space, another key, or the chord with one more modifier", () => {
    for (const mac of [true, false]) {
      const chord = mac ? { altKey: true } : { ctrlKey: true };
      expect(isOrchestratorTalkChord(press(), mac)).toBe(false);
      expect(isOrchestratorTalkChord(press({ ...chord, code: "KeyK" }), mac)).toBe(false);
      expect(isOrchestratorTalkChord(press({ ...chord, shiftKey: true }), mac)).toBe(false);
      expect(isOrchestratorTalkChord(press({ ...chord, metaKey: true }), mac)).toBe(false);
      expect(isOrchestratorTalkChord(press({ altKey: true, ctrlKey: true }), mac)).toBe(false); // AltGr
    }
  });

  it("works wherever focus is: a text field, a dialog", () => {
    expect(isOrchestratorTalkChord(press({ altKey: true, target: element("textarea") }), true)).toBe(true);
    expect(isOrchestratorTalkChord(press({ altKey: true, target: element("button", "dialog") }), true)).toBe(true);
  });
});

describe("isChatTalkKey", () => {
  it("is Space outside a text field, and only the chord inside one", () => {
    expect(isChatTalkKey(press())).toBe(true);
    expect(isChatTalkKey(press({ target: element("button") }))).toBe(true);
    const box = element("textarea");
    expect(isChatTalkKey(press({ target: box }))).toBe(false);
    expect(isChatTalkKey(press({ target: box, altKey: true }))).toBe(true);
    expect(isChatTalkKey(press({ target: box, ctrlKey: true }))).toBe(true);
  });

  it("leaves dialogs, menus, Cmd+Space and other keys alone", () => {
    expect(isChatTalkKey(press({ target: element("button", "dialog") }))).toBe(false);
    expect(isChatTalkKey(press({ target: element("button", "menu"), altKey: true }))).toBe(false);
    expect(isChatTalkKey(press({ metaKey: true }))).toBe(false);
    expect(isChatTalkKey(press({ code: "Enter" }))).toBe(false);
  });
});

describe("isChatFieldHoldKey", () => {
  it("is plain Space in a text field inside the composer, and nothing else", () => {
    const composer = document.createElement("div");
    const box = document.createElement("textarea");
    const button = document.createElement("button");
    composer.append(box, button);
    document.body.appendChild(composer);
    expect(isChatFieldHoldKey(press({ target: box }), composer)).toBe(true);
    expect(isChatFieldHoldKey(press({ target: button }), composer)).toBe(false);
    for (const modifier of ["altKey", "ctrlKey", "metaKey", "shiftKey"] as const)
      expect(isChatFieldHoldKey(press({ target: box, [modifier]: true }), composer)).toBe(false);
    expect(isChatFieldHoldKey(press({ target: box, code: "KeyA" }), composer)).toBe(false);
    expect(isChatFieldHoldKey(press({ target: element("textarea") }), composer)).toBe(false);
    expect(isChatFieldHoldKey(press({ target: box }), null)).toBe(false);
  });
});
