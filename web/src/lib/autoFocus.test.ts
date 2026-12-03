import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { mayAutoFocus } from "./autoFocus";

function pointer(coarse: boolean) {
  vi.stubGlobal(
    "matchMedia",
    vi.fn((query: string) => ({ matches: coarse && query.includes("coarse"), addEventListener: () => {}, removeEventListener: () => {} })),
  );
}

function add<K extends keyof HTMLElementTagNameMap>(tag: K, parent: HTMLElement = document.body): HTMLElementTagNameMap[K] {
  return parent.appendChild(document.createElement(tag));
}

describe("mayAutoFocus", () => {
  afterEach(() => {
    document.body.innerHTML = "";
    vi.unstubAllGlobals();
  });

  it("allows focus when nothing else holds the cursor", () => {
    pointer(false);
    expect(mayAutoFocus(add("textarea"))).toBe(true);
  });

  it("never on a touch screen, so the keyboard does not pop up unasked", () => {
    pointer(true);
    expect(mayAutoFocus(add("textarea"))).toBe(false);
  });

  it("not while the person is typing in another field", () => {
    pointer(false);
    const target = add("textarea");
    const other = add("input");
    other.focus();
    expect(mayAutoFocus(target)).toBe(false);
  });

  it("a focused button is no reason to hold back", () => {
    pointer(false);
    const target = add("textarea");
    add("button").focus();
    expect(mayAutoFocus(target)).toBe(true);
  });

  function tabs() {
    const list = add("div");
    list.setAttribute("role", "tablist");
    const tab = add("button", list);
    tab.setAttribute("role", "tab");
    tab.textContent = "Conversation";
    return tab;
  }

  it("not when the keyboard brought the focus to a tab, so the arrow keys keep moving between tabs", async () => {
    pointer(false);
    const user = userEvent.setup();
    const target = add("textarea");
    const tab = tabs();
    tab.focus();
    await user.keyboard("{ArrowRight}");
    expect(tab).toHaveFocus();
    expect(mayAutoFocus(target)).toBe(false);
  });

  it("a tab focused by a mouse click is no reason to hold back", async () => {
    pointer(false);
    const user = userEvent.setup();
    const target = add("textarea");
    const tab = tabs();
    await user.keyboard("{ArrowRight}");
    await user.click(tab);
    expect(tab).toHaveFocus();
    expect(mayAutoFocus(target)).toBe(true);
  });

  it("not behind a modal dialog, but inside one is fine", () => {
    pointer(false);
    const dialog = add("div");
    dialog.setAttribute("role", "dialog");
    dialog.setAttribute("aria-modal", "true");
    expect(mayAutoFocus(add("textarea"))).toBe(false);
    expect(mayAutoFocus(add("textarea", dialog))).toBe(true);
  });
});
