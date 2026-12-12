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
    expect(screen.getByText(/curl -fsS/)).toHaveTextContent("/api/v1/connect/download/start");
    await user.type(screen.getByRole("textbox",{name:/Enter the code/}),"abcdef123456");
    expect(calls.every(c => c.method==="GET")).toBe(true);
    await user.click(screen.getByRole("button",{name:"Replace MacBook"}));
    await waitFor(() => expect(calls.find(c => c.method==="POST")?.body).toEqual({action:"pair",code:"abcdef123456"}));
    expect(await screen.findByText(/5173 → 127.0.0.1:5181/)).toBeInTheDocument();
  });
});
