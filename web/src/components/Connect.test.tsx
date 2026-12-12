import {screen, waitFor} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {afterEach, describe, expect, it, vi} from "vitest";
import {renderWithClient, stubApi} from "../test/render";
import {Connect} from "./Connect";

describe("Connect computer", () => {
  afterEach(() => vi.unstubAllGlobals());
  it("keeps the current laptop active until a code is confirmed and shows the assigned port", async () => {
    const user = userEvent.setup();
    const initial = {name:"MacBook",online:true,ports:[],fallback:false};
    const calls = stubApi((call) => {
      if (call.path === "/connect/status") return {body:{data:initial}};
      if (call.path === "/connect/action") return {body:{data:{...initial,name:"Studio",ports:[{port:5173,local:5181}]}}};
    });
    renderWithClient(<Connect />);
    await user.click(screen.getByRole("button",{name:"Connect computer"}));
    await user.click(await screen.findByRole("button",{name:"Switch computer"}));
    await user.click(screen.getByText("Use a pairing code instead"));
    expect(screen.getByText(/curl -fsS/)).toHaveTextContent("/api/v1/connect/download/start");
    await user.type(screen.getByRole("textbox",{name:/Enter the code/}),"abcdef123456");
    expect(calls.every(c => c.method==="GET")).toBe(true);
    await user.click(screen.getByRole("button",{name:"Replace MacBook"}));
    await waitFor(() => expect(calls.find(c => c.method==="POST")?.body).toEqual({action:"pair",code:"abcdef123456"}));
    expect(await screen.findByText(/5173 → 127.0.0.1:5181/)).toBeInTheDocument();
  });
});

describe("Single-use pairing command", () => {
  afterEach(() => vi.unstubAllGlobals());
  it("copies fresh shell and PowerShell commands without putting the invitation in a URL", async () => {
    const user = userEvent.setup();
    vi.stubGlobal("ClipboardItem",undefined);
    let serial = 0;
    const calls = stubApi((call) => {
      if (call.path === "/connect/status") return {body:{data:{name:"",online:false,ports:[]}}};
      if (call.path === "/connect/action") return {body:{data:{invite:String(++serial).repeat(64)}}};
    });
    renderWithClient(<Connect />);
    await user.click(screen.getByRole("button",{name:"Connect computer"}));
    await user.click(await screen.findByRole("button",{name:"Copy one-time command"}));
    await screen.findByText(/Copied · create another/);
    const shell = await navigator.clipboard.readText();
    expect(shell).toContain("'invite="+"1".repeat(64)+"'");
    expect(shell).toContain("/api/v1/connect/download/start'; } | sh -s --");
    await user.click(screen.getByRole("button",{name:"Windows PowerShell"}));
    await user.click(screen.getByRole("button",{name:"Copy one-time command"}));
    await screen.findByText(/Copied · create another/);
    const ps = await navigator.clipboard.readText();
    expect(ps).toContain("/api/v1/connect/download/start.ps1'");
    expect(ps).toContain("'"+ "2".repeat(64)+"'");
    expect(calls.filter(c => c.method==="POST").map(c=>c.body)).toEqual([{action:"invite"},{action:"invite"}]);
  });
});
