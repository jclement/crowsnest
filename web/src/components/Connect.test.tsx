import {screen, waitFor} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {afterEach, describe, expect, it, vi} from "vitest";
import {renderWithClient, stubApi} from "../test/render";
import {Connect, ProjectPreviews} from "./Connect";

describe("Connect computer", () => {
  afterEach(() => vi.unstubAllGlobals());
  it("opens a named preview from its own project using the host port", async () => {
    const user = userEvent.setup();
    const data = {name:"Studio", online:true, ports:[
      {port:5173,local:5181,name:"UI",dir:"/private/tmp/site/web"},
      {port:5200,local:5200,name:"Other",dir:"/tmp/site-old"},
      {port:5201,local:5201,name:"VM",dir:"/tmp/site",project:3},
    ]};
    const calls = stubApi(call => {
      if (call.path === "/auth/me") return {body:{data:{features:{connect:true}}}};
      if (call.path.startsWith("/connect/")) return {body:{data}};
    });
    renderWithClient(<ProjectPreviews dir="/tmp/site" />);
    await user.click(await screen.findByRole("button",{name:/UI · 5181/}));
    expect(screen.queryByText(/Other|VM/)).not.toBeInTheDocument();
    await waitFor(() => expect(calls.find(c => c.method==="POST")?.body).toEqual({action:"open",port:5173}));
    expect(await screen.findByText("Opened on Studio")).toBeInTheDocument();
  });
  it("saves host exclusions and keeps the sheet open through port updates", async () => {
    const user = userEvent.setup();
    const initial = {name:"Studio",id:"one",online:true,ports:[{port:5173,auto:true,local:5181}],policy:{enabled:true,excluded:[5432]}};
    const calls = stubApi((call) => {
      if (call.path === "/connect/status") return {body:{data:initial}};
      if (call.path === "/connect/action") return {body:{data:{...initial,ports:[],policy:{enabled:true,excluded:[5173,5432]}}}};
    });
    renderWithClient(<Connect />);
    await user.click(screen.getByRole("button",{name:"Connect computer"}));
    await user.click(await screen.findByRole("button",{name:"Exclude"}));
    await user.click(await screen.findByText(/Excluded on this host · 5173, 5432/));
    expect(calls.find(c=>c.method==="POST")?.body).toEqual({action:"port-policy",policy:{enabled:true,excluded:[5432,5173]}});
    expect(screen.queryByText(/5173 →/)).not.toBeInTheDocument();
    await user.click(screen.getByRole("button",{name:"Allow 5173"}));
    expect(calls.filter(c=>c.method==="POST")[1]?.body).toEqual({action:"port-policy",policy:{enabled:true,excluded:[5432]}});
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });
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
    expect(await screen.findByText("Connected to Studio")).toBeInTheDocument();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button",{name:"Manage ports"}));
    expect(await screen.findByText(/5173 → 127.0.0.1:5181/)).toBeInTheDocument();
  });
});

describe("Single-use pairing command", () => {
  afterEach(() => vi.unstubAllGlobals());
  it.each([
    {name:"",online:false,id:""},
    {name:"Studio",online:true,id:"old"},
  ])("closes on a newly paired computer after polling, even with the same name ($id)", async (before) => {
    const user = userEvent.setup();
    const current = {...before,ports:[]};
    stubApi((call) => {
      if (call.path === "/connect/status") return {body:{data:current}};
    });
    const {queryClient} = renderWithClient(<Connect />);
    await user.click(screen.getByRole("button",{name:"Connect computer"}));
    await screen.findByText(before.online ? "Forwarded ports" : "Run on your computer");
    await queryClient.refetchQueries({queryKey:["connect","status"]});
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    expect(screen.queryByText("Connected to Studio")).not.toBeInTheDocument();
    Object.assign(current,{name:"Studio",online:true,id:"new"});
    await queryClient.refetchQueries({queryKey:["connect","status"]});
    expect(await screen.findByText("Connected to Studio")).toBeInTheDocument();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button",{name:"Connect computer"}));
    await screen.findByText("Forwarded ports");
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    expect(screen.getAllByText("Connected to Studio")).toHaveLength(1);
  });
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
